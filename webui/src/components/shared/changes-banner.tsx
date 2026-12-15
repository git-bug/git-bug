// Row at the top of an issue list telling that issues changed since the list
// was loaded, with a button to refresh it.  The count is null when unknown,
// after the live updates reconnected.  While refreshing the button is disabled,
// and after a failure it offers Retry.  Used by the issue list and the user
// profile pages, which offer the refresh rather than moving under the user.

import { RefreshCw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface ChangesBannerProps {
  count: number | null;
  failed?: boolean;
  refreshing?: boolean;
  onRefresh: () => void;
  className?: string;
}

function message({ count, refreshing, failed }: ChangesBannerProps) {
  if (refreshing) return "Refreshing issues…";
  if (failed) return "Couldn’t refresh issues";
  if (count === null) return "Issues may have changed";
  return count === 1 ? "1 issue changed" : `${count} issues changed`;
}

export function ChangesBanner(props: ChangesBannerProps) {
  const { count, failed, refreshing, onRefresh, className } = props;
  if (!refreshing && !failed && count === 0) return null;

  return (
    <div
      role="status"
      className={cn(
        "border-border bg-muted/50 flex items-center justify-between gap-2 border-b px-4 py-2 text-sm",
        className,
      )}
    >
      <span className="text-muted-foreground">{message(props)}</span>
      <Button variant="outline" size="sm" onClick={onRefresh} disabled={refreshing}>
        <RefreshCw data-icon="inline-start" />
        {failed ? "Retry" : "Refresh"}
      </Button>
    </div>
  );
}
