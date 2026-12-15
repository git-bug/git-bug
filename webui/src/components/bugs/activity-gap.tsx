import { ArrowDown, ArrowUp, LoaderCircle, UnfoldVertical } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

import { ACTIVITY_PAGE_SIZE, type ActivityDirection } from "./issue-detail";

interface ActivityGapProps {
  hidden: number;
  loading: ActivityDirection | null;
  failed: boolean;
  loadActivity: (direction: ActivityDirection) => Promise<void>;
}

export function ActivityGap({ hidden, loading, failed, loadActivity }: ActivityGapProps) {
  const multiple = hidden > ACTIVITY_PAGE_SIZE;
  const noun = hidden === 1 ? "event" : "events";

  function action(direction: ActivityDirection, text: string, label = text) {
    return (
      <Button
        variant="ghost"
        className={cn(
          "relative h-11 border-0 px-0.5 text-[13px] min-[375px]:px-2 min-[375px]:text-sm sm:h-9",
          multiple && direction === "all"
            ? "text-muted-foreground"
            : "text-primary hover:text-primary hover:bg-primary/5",
        )}
        aria-label={label}
        disabled={loading !== null}
        focusableWhenDisabled
        onClick={() => void loadActivity(direction)}
      >
        <span
          className={cn("inline-flex items-center gap-1", loading === direction && "invisible")}
        >
          {direction === "older" && <ArrowUp aria-hidden className="size-3.5" />}
          {!multiple && <UnfoldVertical aria-hidden />}
          {text}
          {direction === "newer" && <ArrowDown aria-hidden className="size-3.5" />}
        </span>
        {loading === direction && (
          <LoaderCircle aria-hidden className="absolute motion-safe:animate-spin" />
        )}
      </Button>
    );
  }

  return (
    <div className="sm:ml-11">
      <span role="status" className="sr-only">
        {loading ? "Loading activity…" : `${hidden} ${noun} hidden`}
      </span>
      <div className="flex items-center gap-0.5 min-[375px]:gap-1">
        <span className="bg-border h-px flex-1" />
        {multiple ? (
          <>
            {action("older", "Load older")}
            <span className="bg-border h-4 w-px" />
            {action("all", `Show all ${hidden}`, `Show all ${hidden} hidden events`)}
            <span className="bg-border h-4 w-px" />
            {action("newer", "Load newer")}
          </>
        ) : (
          action("all", `Show ${hidden} more ${noun}`)
        )}
        <span className="bg-border h-px flex-1" />
      </div>
      {failed && (
        <p role="alert" className="text-destructive mt-1 text-center text-sm">
          Couldn’t load activity. Try again.
        </p>
      )}
    </div>
  );
}
