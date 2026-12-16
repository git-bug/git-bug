import { useReadQuery } from "@apollo/client/react";
import { createFileRoute, Link, Navigate, useLoaderData } from "@tanstack/react-router";

import { EmptyState } from "@/components/shared/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { preferredBoard } from "@/lib/board-preference";
import { usePageTitle } from "@/lib/page-title";

export const Route = createFileRoute("/$repo/_boards/boards/")({
  validateSearch: (search): { open?: "last" } => (search.open === "last" ? { open: "last" } : {}),
  component: RouteComponent,
  pendingComponent: BoardListSkeleton,
});

// Board list page (/:repo/boards): every board of the repository, the most
// recently created first.
function RouteComponent() {
  usePageTitle("Boards");
  const { repo } = Route.useParams();
  const { open } = Route.useSearch();
  const { boardListRef } = useLoaderData({ from: "/$repo/_boards" });
  const { data } = useReadQuery(boardListRef);
  const boards = data?.repository?.allBoards.nodes ?? [];

  // Only the tab requests automatic selection. Replace the intermediate URL
  // so Back, bookmarks and the switcher's All boards link stay predictable.
  if (open === "last") {
    const board = preferredBoard(repo, boards);
    return board ? (
      <Navigate to="/$repo/boards/$id" params={{ repo, id: board.humanId }} replace />
    ) : (
      <Navigate to="/$repo/boards" params={{ repo }} replace />
    );
  }

  return (
    <div>
      <h1 className="mb-4 text-xl font-semibold">Boards</h1>
      <div className="divide-border border-border divide-y rounded-md border">
        {boards.length === 0 && <EmptyState>No boards yet.</EmptyState>}
        {boards.map((board) => (
          <div key={board.id} className="px-4 py-3.5 wrap-anywhere">
            <Link
              to="/$repo/boards/$id"
              params={{ repo, id: board.humanId }}
              className="text-foreground hover:text-primary font-medium hover:underline"
            >
              {board.title}
            </Link>
            {board.description && (
              <p className="text-muted-foreground mt-0.5 text-sm">{board.description}</p>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

function BoardListSkeleton() {
  return (
    <div>
      <Skeleton className="mb-4 h-7 w-32" />
      <div className="divide-border border-border divide-y rounded-md border">
        {Array.from({ length: 3 }).map((_, i) => (
          <div key={i} className="space-y-2 px-4 py-3.5">
            <Skeleton className="h-4 w-1/4" />
            <Skeleton className="h-3 w-1/2" />
          </div>
        ))}
      </div>
    </div>
  );
}
