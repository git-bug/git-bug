import { useReadQuery } from "@apollo/client/react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { formatDistanceToNow } from "date-fns";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { EmptyState } from "@/components/shared/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const BOARD_LIST_QUERY = graphql(`
  query BoardList($ref: String) {
    repository(ref: $ref) {
      name
      allBoards {
        nodes {
          id
          humanId
          title
          description
          lastEdit
        }
      }
    }
  }
`);

export const Route = createFileRoute("/$repo/boards/")({
  component: RouteComponent,
  pendingComponent: BoardListSkeleton,
  loader: async ({ context: { preloadQuery, ref } }) => {
    const boardListRef = preloadQuery(BOARD_LIST_QUERY, {
      fetchPolicy: "network-only",
      variables: { ref },
    });
    return { boardListRef: await preloadQuery.toPromise(boardListRef) };
  },
});

// Board list page (/:repo/boards): every board, the most recently created first.
function RouteComponent() {
  const { ref } = Route.useRouteContext();
  const { repo } = Route.useParams();
  const { boardListRef } = Route.useLoaderData();
  const { data } = useReadQuery(boardListRef);
  const boards = data?.repository?.allBoards.nodes ?? [];

  useEntitiesChanged(ref, EntityType.Board, null, useRefetch(BOARD_LIST_QUERY));

  return (
    <div>
      <h1 className="mb-4 text-xl font-semibold">Boards</h1>
      <div className="border-border divide-border divide-y rounded-md border">
        {boards.length === 0 && <EmptyState>No boards yet.</EmptyState>}
        {boards.map((board) => (
          <div key={board.id} className="hover:bg-muted px-4 py-3.5 transition-colors">
            <Link
              to="/$repo/boards/$id"
              params={{ repo, id: board.humanId }}
              className="text-foreground hover:text-primary font-medium hover:underline"
            >
              {board.title}
            </Link>
            {board.description && <p className="mt-0.5 text-sm">{board.description}</p>}
            <p className="text-muted-foreground mt-1 text-[13px]">
              Updated {formatDistanceToNow(new Date(board.lastEdit), { addSuffix: true })}
            </p>
          </div>
        ))}
      </div>
    </div>
  );
}

function BoardListSkeleton() {
  return (
    <div className="divide-border divide-y">
      {Array.from({ length: 3 }).map((_, i) => (
        <div key={i} className="space-y-2 px-4 py-3.5">
          <Skeleton className="h-4 w-1/4" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  );
}
