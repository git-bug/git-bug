import { useReadQuery } from "@apollo/client/react";
import { createFileRoute, useLoaderData } from "@tanstack/react-router";
import { useEffect } from "react";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { BoardSwitcher } from "@/components/boards/board-switcher";
import { EmptyState } from "@/components/shared/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { rememberBoard } from "@/lib/board-preference";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";
import { usePageTitle } from "@/lib/page-title";

const BOARD_DETAIL_QUERY = graphql(`
  query BoardDetail($repo: String!, $prefix: String!) {
    repository(ref: $repo) {
      name
      board(prefix: $prefix) {
        id
        title
        description
      }
    }
  }
`);

export const Route = createFileRoute("/$repo/_boards/boards/$id")({
  staticData: { fullWidth: true },
  component: RouteComponent,
  pendingComponent: BoardSkeleton,
  loader: async ({ context: { preloadQuery }, params: { repo, id } }) => {
    const boardDetailRef = preloadQuery(BOARD_DETAIL_QUERY, {
      fetchPolicy: "network-only",
      variables: { repo, prefix: id },
    });
    return { boardDetailRef: await preloadQuery.toPromise(boardDetailRef) };
  },
});

// Board page (/:repo/boards/:id), using the whole width of the window. The
// board itself is a placeholder for now.
function RouteComponent() {
  const { repo, id } = Route.useParams();
  const { boardListRef } = useLoaderData({ from: "/$repo/_boards" });
  const { boardDetailRef } = Route.useLoaderData();
  const { data } = useReadQuery(boardDetailRef);
  const { data: boardsData } = useReadQuery(boardListRef);

  const board = data?.repository?.board;
  usePageTitle(board ? `${board.title} · Boards` : "Board not found");
  const refetch = useRefetch(BOARD_DETAIL_QUERY, { repo, prefix: id }, "this board");
  useEntitiesChanged(repo, EntityType.Board, board ? [board.id] : [], refetch);
  const boards = boardsData?.repository?.allBoards;

  // Only a displayed board counts as a visit, never a link preload.
  const boardId = board?.id;
  useEffect(() => {
    if (boardId) rememberBoard(repo, boardId);
  }, [repo, boardId]);

  if (!board) {
    return <EmptyState className="py-16">Board not found.</EmptyState>;
  }

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-xl font-semibold wrap-anywhere">
          {boards ? <BoardSwitcher repo={repo} boards={boards} current={board} /> : board.title}
        </h1>
        {board.description && (
          <p className="text-muted-foreground mt-1 text-sm wrap-anywhere">{board.description}</p>
        )}
      </div>
      <div className="border-border text-muted-foreground flex min-h-96 items-center justify-center rounded-lg border border-dashed text-sm">
        The columns and the cards of the board will show here.
      </div>
    </div>
  );
}

function BoardSkeleton() {
  return (
    <div className="flex flex-col gap-4">
      <Skeleton className="h-7 w-64" />
      <Skeleton className="min-h-96 rounded-lg" />
    </div>
  );
}
