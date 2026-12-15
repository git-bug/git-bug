import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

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

// Keep the labels shared by the issue list and detail pages current while
// navigating within the section. Changes elsewhere are picked up on re-entry.
export const Route = createFileRoute("/$repo/_issues")({
  staticData: { section: "issues" },
  component: IssuesLayout,
  // Not awaited, so that only the pages reading the labels wait for them or fail
  // with them. On re-entry those pages show the cached labels meanwhile.
  loader: ({ context: { preloadQuery }, params: { repo } }) => ({
    labelsRef: preloadQuery(REPO_LABELS_QUERY, {
      fetchPolicy: "cache-and-network",
      variables: { repo },
    }),
  }),
});

function IssuesLayout() {
  const { repo } = Route.useParams();
  const refetchLabels = useRefetch(REPO_LABELS_QUERY, { repo }, "labels");
  useEntitiesChanged(repo, EntityType.Bug, null, refetchLabels);
  useEntitiesChanged(repo, EntityType.Config, null, refetchLabels);
  return <Outlet />;
}
