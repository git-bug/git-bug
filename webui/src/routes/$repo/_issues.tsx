import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";
import { REPO_LABELS_QUERY } from "@/lib/repo-labels";

// Keep the labels shared by the issue list and detail pages current while
// navigating within the section. Changes elsewhere are picked up on re-entry.
export const Route = createFileRoute("/$repo/_issues")({
  staticData: { section: "issues" },
  component: IssuesLayout,
  // Not awaited, so that no page waits for the labels or fails with them: those
  // showing them read the cache, or share this request, with useRepoLabels.
  loader: ({ context: { client }, params: { repo } }) => {
    client
      .query({ query: REPO_LABELS_QUERY, variables: { repo }, fetchPolicy: "network-only" })
      .catch(() => {});
  },
});

function IssuesLayout() {
  const { repo } = Route.useParams();
  const refetchLabels = useRefetch(REPO_LABELS_QUERY, { repo }, "labels");
  useEntitiesChanged(repo, EntityType.Bug, null, refetchLabels);
  useEntitiesChanged(repo, EntityType.Config, null, refetchLabels);
  return <Outlet />;
}
