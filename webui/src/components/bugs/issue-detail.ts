import type { ApolloClient } from "@apollo/client";
import { useApolloClient, useQuery } from "@apollo/client/react";
import { useState } from "react";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import type { BugDetailQuery } from "@/__generated__/graphql";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const BUG_DETAIL_QUERY = graphql(`
  query BugDetail(
    $repo: String!
    $prefix: String!
    $openingSize: Int!
    $after: String
    $last: Int
    $boundarySize: Int!
  ) {
    repository(ref: $repo) {
      name
      bug(prefix: $prefix) {
        ...BugSummary
        id
        humanId
        title
        status
        createdAt
        labels {
          name
          color {
            R
            G
            B
          }
          ...LabelFields
        }
        author {
          humanId
          displayName
        }
        lastEdit
        participants {
          nodes {
            ...IdentitySummary
          }
        }
        opening: timeline(first: $openingSize) {
          pageInfo {
            endCursor
          }
          nodes {
            id
          }
          ...TimelineItems
        }
        boundary: timeline(last: $boundarySize) {
          pageInfo {
            startCursor
          }
        }
        timeline(after: $after, last: $last) {
          pageInfo {
            startCursor
          }
          totalCount
          nodes {
            id
          }
          ...TimelineItems
        }
      }
    }
  }
`);

const HIDDEN_ACTIVITY = graphql(`
  query HiddenActivity(
    $repo: String!
    $prefix: String!
    $after: String!
    $before: String!
    $first: Int
    $backward: Boolean!
    $last: Int
    $boundarySize: Int!
  ) {
    repository(ref: $repo) {
      name
      bug(prefix: $prefix) {
        id
        boundary: timeline(before: $before, last: $boundarySize) @include(if: $backward) {
          pageInfo {
            startCursor
          }
        }
        timeline(after: $after, before: $before, first: $first, last: $last) {
          pageInfo {
            startCursor
            endCursor
          }
          nodes {
            id
          }
          ...TimelineItems
        }
      }
    }
  }
`);

export const ACTIVITY_PAGE_SIZE = 50;
const boundarySize = ACTIVITY_PAGE_SIZE + 1;

// The cursor one item before the last page lets subsequent refetches use
// "after" instead of a moving "last". Only its cursor is requested.
export async function loadIssue(client: ApolloClient, repo: string, prefix: string) {
  const openingSize = 4;
  const request = {
    query: BUG_DETAIL_QUERY,
    variables: { repo, prefix, openingSize, last: ACTIVITY_PAGE_SIZE, boundarySize },
  };
  await client.query({ ...request, fetchPolicy: "network-only" });
  // Cache reads include all the fields selected by fragments.
  const data = client.cache.readQuery(request);
  if (!data) throw new Error("Missing issue data");
  const bug = data.repository?.bug;
  const after =
    bug && bug.timeline.totalCount > ACTIVITY_PAGE_SIZE ? bug.boundary.pageInfo.startCursor : null;
  client.cache.writeQuery({
    query: BUG_DETAIL_QUERY,
    variables: { repo, prefix, openingSize, after, boundarySize },
    data,
  });
  return { openingSize, after };
}

type Issue = NonNullable<NonNullable<BugDetailQuery["repository"]>["bug"]>;

function hiddenCount(bug: Issue) {
  return Math.max(
    0,
    bug.timeline.totalCount - bug.timeline.nodes.length - bug.opening.nodes.length,
  );
}

type ActivityRange = { openingSize: number; after: string | null };
export type ActivityDirection = "older" | "newer" | "all";

export function useIssueDetail(repo: string, prefix: string, initial: ActivityRange) {
  const client = useApolloClient();
  const [range, setRange] = useState(initial);
  const [loading, setLoading] = useState<ActivityDirection | null>(null);
  const [failed, setFailed] = useState(false);
  const variables = { repo, prefix, ...range, boundarySize };
  const { data, previousData } = useQuery(BUG_DETAIL_QUERY, { variables });
  const bug = (data ?? previousData)?.repository?.bug;
  const hidden = bug ? hiddenCount(bug) : 0;

  const refetch = useRefetch(BUG_DETAIL_QUERY, variables, "this issue");
  useEntitiesChanged(repo, EntityType.Bug, bug ? [bug.id] : [], refetch);
  // the names and avatars it shows, of every identity it may show
  useEntitiesChanged(repo, EntityType.Identity, bug ? null : [], refetch);

  async function loadActivity(direction: ActivityDirection) {
    const before = bug?.timeline.pageInfo.startCursor;
    const after = bug?.opening.pageInfo.endCursor;
    if (!before || !after || loading) return;
    setLoading(direction);
    setFailed(false);
    try {
      const request = {
        query: HIDDEN_ACTIVITY,
        variables: {
          repo,
          prefix,
          after,
          before,
          first: direction === "older" ? ACTIVITY_PAGE_SIZE : null,
          last: direction === "newer" ? ACTIVITY_PAGE_SIZE : null,
          backward: direction === "newer",
          boundarySize,
        },
      };
      await client.query({ ...request, fetchPolicy: "network-only" });
      const page = client.cache.readQuery(request)?.repository?.bug;
      // Preserve live updates that arrived while the gap was loading.
      const current = client.cache.readQuery({ query: BUG_DETAIL_QUERY, variables });
      const repository = current?.repository;
      const issue = repository?.bug;
      if (
        !page ||
        !issue ||
        page.id !== issue.id ||
        issue.opening.pageInfo.endCursor !== after ||
        issue.timeline.pageInfo.startCursor !== before
      ) {
        throw new Error("The issue changed while loading activity");
      }

      // Grow the opening by count and the recent activity by cursor. These
      // bounds also keep both ends expanded on subsequent live refetches.
      const { nodes, pageInfo } = page.timeline;
      const next = { ...range };
      const expanded = { ...issue };
      if (direction === "older") {
        next.openingSize += nodes.length;
        expanded.opening = {
          ...issue.opening,
          pageInfo,
          nodes: [...issue.opening.nodes, ...nodes],
        };
      } else {
        next.after = page.boundary?.pageInfo.startCursor ?? after;
        expanded.timeline = {
          ...issue.timeline,
          pageInfo,
          nodes: [...nodes, ...issue.timeline.nodes],
        };
      }
      client.cache.writeQuery({
        query: BUG_DETAIL_QUERY,
        variables: { ...variables, ...next },
        data: { repository: { ...repository, bug: expanded } },
      });
      setRange(next);
    } catch {
      setFailed(true);
    } finally {
      setLoading(null);
    }
  }

  return { bug, activity: { hidden, loading, failed, loadActivity } };
}
