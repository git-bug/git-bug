import { Link } from "@tanstack/react-router";
import { Check, ChevronDown } from "lucide-react";
import { useState } from "react";

import { useFragment, type FragmentType } from "@/__generated__/fragment-masking";
import { graphql } from "@/__generated__/gql";
import { buttonVariants } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

export const BOARD_SWITCHER_BOARDS_FRAGMENT = graphql(`
  fragment BoardSwitcherBoards on BoardConnection {
    nodes {
      id
      humanId
      title
    }
  }
`);

interface BoardSwitcherProps {
  repo: string;
  boards: FragmentType<typeof BOARD_SWITCHER_BOARDS_FRAGMENT>;
  current: { id: string; title: string };
}

const itemClass =
  "flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-sm transition-colors focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring";
const itemCurrent = "bg-accent text-accent-foreground";
const itemOther = "text-foreground hover:bg-accent hover:text-accent-foreground";

// Button opening the list of the boards of a repository, to go to another one
// or to the page listing them.
export function BoardSwitcher({ repo, boards: boardsProp, current }: BoardSwitcherProps) {
  const { nodes: boards } = useFragment(BOARD_SWITCHER_BOARDS_FRAGMENT, boardsProp);
  // closed on following a link, as the page under it may stay mounted
  const [open, setOpen] = useState(false);
  const close = () => setOpen(false);

  if (boards.length < 2) return current.title;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className={cn(
          buttonVariants({ variant: "ghost" }),
          "-ml-2 h-auto max-w-full gap-1 px-2 py-1 text-left text-xl font-semibold whitespace-normal",
        )}
      >
        <span className="min-w-0 wrap-anywhere">{current.title}</span>
        <span className="sr-only">Switch board</span>
        <ChevronDown className="size-4" />
      </PopoverTrigger>
      <PopoverContent
        side="bottom"
        align="start"
        className="max-h-(--available-height) w-64 gap-0 overflow-y-auto p-1"
      >
        <PopoverTitle className="text-muted-foreground px-2 pt-1.5 pb-1 text-xs font-semibold">
          Switch board
        </PopoverTitle>
        <ul className="max-h-80 min-h-8 overflow-y-auto">
          {boards.map((board) => {
            const isCurrent = board.id === current.id;
            return (
              <li key={board.id}>
                <Link
                  to="/$repo/boards/$id"
                  params={{ repo, id: board.humanId }}
                  aria-current={isCurrent ? "page" : undefined}
                  onClick={close}
                  className={cn(itemClass, isCurrent ? itemCurrent : itemOther)}
                >
                  <span className="truncate">{board.title}</span>
                  {isCurrent && <Check className="ml-auto size-3 shrink-0" />}
                </Link>
              </li>
            );
          })}
        </ul>
        <div className="border-border mt-1 border-t pt-1">
          {/* exact, or a board page, being under its path, would make it the current page */}
          <Link
            to="/$repo/boards"
            params={{ repo }}
            activeOptions={{ exact: true }}
            onClick={close}
            className={cn(itemClass, itemOther)}
          >
            All boards
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}
