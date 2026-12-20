import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const BOARD_LIST_QUERY = graphql(`
  query BoardList($ref: String) {
    repository(ref: $ref) {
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
    handler: async ({ context: { preloadQuery, ref } }) => {
      const boardListRef = preloadQuery(BOARD_LIST_QUERY, {
        fetchPolicy: "network-only",
        variables: { ref },
      });
      return { boardListRef: await preloadQuery.toPromise(boardListRef) };
    },
  },
});

function BoardsLayout() {
  const { ref } = Route.useRouteContext();
  useEntitiesChanged(ref, EntityType.Board, null, useRefetch(BOARD_LIST_QUERY));
  return <Outlet />;
}
