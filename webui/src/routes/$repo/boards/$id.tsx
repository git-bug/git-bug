import { useReadQuery } from "@apollo/client/react";
import { createFileRoute } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { Kanban } from "@/components/boards/kanban";
import { EmptyState } from "@/components/shared/empty-state";
import { BackLink } from "@/components/ui/back-link";
import { Skeleton } from "@/components/ui/skeleton";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

const BOARD_DETAIL_QUERY = graphql(`
  query BoardDetail($ref: String, $prefix: String!) {
    repository(ref: $ref) {
      name
      board(prefix: $prefix) {
        id
        title
        description
        columns {
          id
        }
        items {
          nodes {
            id
            ... on BoardBugItem {
              bugId
            }
          }
        }
        ...KanbanBoard
      }
    }
  }
`);

export const Route = createFileRoute("/$repo/boards/$id")({
  component: RouteComponent,
  pendingComponent: BoardSkeleton,
  loader: async ({ context: { preloadQuery, ref }, params: { id } }) => {
    const boardDetailRef = preloadQuery(BOARD_DETAIL_QUERY, {
      fetchPolicy: "network-only",
      variables: { ref, prefix: id },
    });
    return { boardDetailRef: await preloadQuery.toPromise(boardDetailRef) };
  },
});

// Board page (/:repo/boards/:id): the board as a kanban, using the whole window.
function RouteComponent() {
  const { ref } = Route.useRouteContext();
  const { repo } = Route.useParams();
  const { boardDetailRef } = Route.useLoaderData();
  const { data } = useReadQuery(boardDetailRef);

  const board = data?.repository?.board;
  const refetch = useRefetch(BOARD_DETAIL_QUERY);
  useEntitiesChanged(ref, EntityType.Board, board ? [board.id] : [], refetch);
  // the issues it shows, and the ones it would show if they were in the repository
  const bugIds = board?.items.nodes.flatMap((item) => ("bugId" in item ? [item.bugId] : [])) ?? [];
  useEntitiesChanged(ref, EntityType.Bug, bugIds, refetch);

  if (!board) {
    return <EmptyState className="py-16">Board not found.</EmptyState>;
  }

  return (
    <div data-full-page className="flex h-full flex-col">
      <BackLink to="/$repo/boards" params={{ repo }}>
        Back to boards
      </BackLink>
      <h1 className="text-xl font-semibold">{board.title}</h1>
      {board.description && (
        <p className="text-muted-foreground mt-1 text-sm">{board.description}</p>
      )}
      {board.columns.length === 0 && board.items.nodes.length === 0 ? (
        <EmptyState className="py-16">This board has no columns yet.</EmptyState>
      ) : (
        <Kanban repo={repo} board={board} className="mt-4 min-h-0 flex-1" />
      )}
    </div>
  );
}

function BoardSkeleton() {
  return (
    <div data-full-page className="flex h-full flex-col gap-4">
      <Skeleton className="h-7 w-64" />
      <div className="flex min-h-0 flex-1 gap-3">
        {Array.from({ length: 4 }).map((_, i) => (
          <Skeleton key={i} className="w-72 shrink-0 rounded-lg" />
        ))}
      </div>
    </div>
  );
}
