// Kanban view of a board: its columns side by side, each with its items as cards.
// The items without a column come first, in a column of their own.

import { useId } from "react";

import { useFragment, type FragmentType } from "@/__generated__/fragment-masking";
import { graphql } from "@/__generated__/gql";
import { cn } from "@/lib/utils";

import { BoardCard } from "./board-card";

export const KANBAN_BOARD_FRAGMENT = graphql(`
  fragment KanbanBoard on Board {
    columns {
      id
      name
      priorityOrdered
    }
    items {
      nodes {
        id
        column {
          id
        }
        ...BoardCard
      }
    }
  }
`);

interface KanbanProps {
  repo: string;
  board: FragmentType<typeof KANBAN_BOARD_FRAGMENT>;
  className?: string;
}

export function Kanban({ repo, board, className }: KanbanProps) {
  const { columns, items } = useFragment(KANBAN_BOARD_FRAGMENT, board);

  // the items come in the order of the board, which each column keeps
  const itemsOf = (columnId: string | null) =>
    items.nodes.filter((item) => (item.column?.id ?? null) === columnId);
  const withoutColumn = itemsOf(null);

  const cards = (columnItems: typeof withoutColumn, ranked: boolean) =>
    columnItems.map((item, i) => (
      <li key={item.id}>
        <BoardCard repo={repo} item={item} rank={ranked ? i + 1 : undefined} />
      </li>
    ));

  return (
    <div className={cn("flex gap-3 overflow-x-auto", className)}>
      {withoutColumn.length > 0 && (
        <Column
          name="No status"
          count={withoutColumn.length}
          className="border-dashed bg-transparent"
        >
          {cards(withoutColumn, false)}
        </Column>
      )}
      {columns.map((column) => {
        const columnItems = itemsOf(column.id);
        return (
          <Column
            key={column.id}
            name={column.name}
            count={columnItems.length}
            priorityOrdered={column.priorityOrdered}
          >
            {cards(columnItems, column.priorityOrdered)}
          </Column>
        );
      })}
    </div>
  );
}

interface ColumnProps {
  name: string;
  count: number;
  priorityOrdered?: boolean;
  className?: string;
  children: React.ReactNode;
}

function Column({ name, count, priorityOrdered = false, className, children }: ColumnProps) {
  const titleId = useId();
  const List = priorityOrdered ? "ol" : "ul";

  return (
    <section
      aria-labelledby={titleId}
      className={cn(
        "border-border bg-muted/60 flex w-72 shrink-0 flex-col rounded-lg border",
        className,
      )}
    >
      <header className="flex items-center gap-2 px-3 py-2 text-sm">
        <h2 id={titleId} className="truncate font-semibold">
          {name}
        </h2>
        <span className="text-muted-foreground">{count}</span>
        {priorityOrdered && (
          <span
            title="The order of this column is its priority: the first one is the one to take first"
            className="bg-primary/10 text-primary ml-auto shrink-0 rounded-full px-2 text-xs font-medium"
          >
            ↑ priority order
          </span>
        )}
      </header>
      <div className="min-h-0 flex-1 space-y-2 overflow-y-auto px-2 pb-2">
        {priorityOrdered && count > 1 && <PriorityEnd>↑ higher priority</PriorityEnd>}
        <List className="space-y-2">{children}</List>
        {priorityOrdered && count > 1 && <PriorityEnd>↓ lower priority</PriorityEnd>}
      </div>
    </section>
  );
}

// Tells what the ends of a priority-ordered column mean.
function PriorityEnd({ children }: { children: React.ReactNode }) {
  return (
    <div
      aria-hidden
      className="text-muted-foreground after:bg-border flex items-center gap-2 px-1 text-xs after:h-px after:flex-1"
    >
      {children}
    </div>
  );
}
