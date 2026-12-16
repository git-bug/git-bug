// Card of a board item in the kanban: an issue, a draft, an issue that is not in
// the repository, or an entity of a type this version doesn't know.

import { Link } from "@tanstack/react-router";
import { CircleCheck } from "lucide-react";

import { Status } from "@/__generated__/enums";
import { useFragment, type FragmentType } from "@/__generated__/fragment-masking";
import { graphql } from "@/__generated__/gql";
import { cn } from "@/lib/utils";

export const BOARD_CARD_FRAGMENT = graphql(`
  fragment BoardCard on BoardItem {
    id
    title
    ... on BoardBugItem {
      bugId
      bug {
        id
        humanId
        status
      }
    }
    ... on BoardUnknownItem {
      namespace
      entityId
    }
  }
`);

interface BoardCardProps {
  repo: string;
  item: FragmentType<typeof BOARD_CARD_FRAGMENT>;
  // place of the item in its column, when the order of the column is its priority
  rank?: number | undefined;
}

export function BoardCard({ repo, item, rank }: BoardCardProps) {
  const data = useFragment(BOARD_CARD_FRAGMENT, item);

  switch (data.__typename) {
    case "BoardDraftItem":
      return (
        <Card className="border-dashed">
          <TopLine rank={rank}>Draft</TopLine>
          <p className={titleClass}>{data.title}</p>
        </Card>
      );

    case "BoardBugItem": {
      if (!data.bug) {
        return (
          <Card>
            <TopLine rank={rank}>#{shortId(data.bugId)}</TopLine>
            <p className="text-muted-foreground text-sm">This issue is not in the repository</p>
          </Card>
        );
      }
      const closed = data.bug.status === Status.Closed;
      return (
        <Card className="hover:border-ring/50 focus-within:border-ring/50 transition-colors">
          <TopLine rank={rank}>
            {closed && (
              <CircleCheck
                role="img"
                aria-label="Closed"
                className="size-3.5 text-purple-600 dark:text-purple-400"
              />
            )}
            #{data.bug.humanId}
          </TopLine>
          {/* the link covers the whole card */}
          <Link
            to="/$repo/issues/$id"
            params={{ repo, id: data.bug.humanId }}
            className={cn(
              titleClass,
              "block outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-2 focus-visible:after:ring-ring",
              closed && "text-muted-foreground",
            )}
          >
            {data.title}
          </Link>
        </Card>
      );
    }

    default:
      return (
        <Card>
          <TopLine rank={rank}>
            {data.namespace} #{shortId(data.entityId)}
          </TopLine>
          <p className="text-muted-foreground text-sm">This version can't show this item</p>
        </Card>
      );
  }
}

const titleClass = "text-sm leading-snug font-medium break-words";

// The start of an id, as the server shortens it for humans: only needed for the
// entities it doesn't have.
function shortId(id: string): string {
  return id.slice(0, 7);
}

function Card({ className, children }: { className?: string; children: React.ReactNode }) {
  return (
    <div
      className={cn(
        "border-border bg-card text-card-foreground relative rounded-md border px-2.5 py-2 shadow-xs",
        className,
      )}
    >
      {children}
    </div>
  );
}

// Above the title: the rank, then what identifies the item.
function TopLine({ rank, children }: { rank: number | undefined; children: React.ReactNode }) {
  return (
    <div className="text-muted-foreground mb-0.5 flex items-center gap-1.5 text-xs">
      {rank !== undefined && (
        <span
          title={`Priority ${rank} in this column`}
          className="bg-primary/10 text-primary min-w-5 rounded px-1 text-center font-semibold"
        >
          {rank}
        </span>
      )}
      {children}
    </div>
  );
}
