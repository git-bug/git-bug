import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const BOARD_LIST_QUERY = graphql(`
  query BoardList($repo: String!) {
    repository(ref: $repo) {
      name
      allBoards {
        ...BoardSwitcherBoards
        nodes {
          id
          humanId
          title
          description
        }
      }
    }
  }
`);

export const Route = createFileRoute("/$repo/_boards")({
  staticData: { section: "boards" },
  component: BoardsLayout,
  // The list and the switcher share a live query while this layout is mounted.
  // Refresh on entry to catch changes made while another section was open.
  shouldReload: ({ cause }) => cause === "enter",
  loader: {
    // Automatic selection must wait for the current list on re-entry.
    staleReloadMode: "blocking",
    handler: async ({ context: { preloadQuery }, params: { repo } }) => {
      const boardListRef = preloadQuery(BOARD_LIST_QUERY, {
        fetchPolicy: "network-only",
        variables: { repo },
      });
      return { boardListRef: await preloadQuery.toPromise(boardListRef) };
    },
  },
});

function BoardsLayout() {
  const { repo } = Route.useParams();
  useEntitiesChanged(repo, EntityType.Board, null, useRefetch(BOARD_LIST_QUERY));
  return <Outlet />;
}
