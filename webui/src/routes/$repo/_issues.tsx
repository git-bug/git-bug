import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const ALL_IDENTITIES_QUERY = graphql(`
  query AllIdentities($repo: String!) {
    repository(ref: $repo) {
      name
      allIdentities(first: 1000) {
        nodes {
          id
          humanId
          name
          email
          login
          displayName
          avatarUrl
        }
      }
    }
  }
`);

const REPO_LABELS_QUERY = graphql(`
  query RepoLabels($repo: String!) {
    repository(ref: $repo) {
      name
      validLabels {
        nodes {
          name
          color {
            R
            G
            B
          }
          ...LabelFields
        }
      }
      knownLabels {
        nodes {
          name
          color {
            R
            G
            B
          }
          ...LabelFields
        }
      }
    }
  }
`);

// Pathless layout route for all issue-related pages under /$repo.
// Preloads labels and identities shared by the issue list, detail,
// new issue form, and user profile pages.
export const Route = createFileRoute("/$repo/_issues")({
  staticData: { section: "issues" },
  component: IssuesLayout,
  beforeLoad: ({ context: { preloadQuery }, params: { repo } }) => {
    const labelsRef = preloadQuery(REPO_LABELS_QUERY, {
      variables: { repo },
    });
    const identitiesRef = preloadQuery(ALL_IDENTITIES_QUERY, {
      variables: { repo },
    });
    return { labelsRef, identitiesRef };
  },
});

// Keeps the shared identities and labels current for the pages reading them,
// like the author filter and the label pickers: a refetch only reaches a query
// a page reads.  The labels change with the bugs using them, and with the config
// defining and allowing them.
function IssuesLayout() {
  const { repo } = Route.useParams();
  useEntitiesChanged(repo, EntityType.Identity, null, useRefetch(ALL_IDENTITIES_QUERY));
  const refetchLabels = useRefetch(REPO_LABELS_QUERY);
  useEntitiesChanged(repo, EntityType.Bug, null, refetchLabels);
  useEntitiesChanged(repo, EntityType.Config, null, refetchLabels);
  return <Outlet />;
}
