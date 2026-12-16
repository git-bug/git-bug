import { createFileRoute } from "@tanstack/react-router";

import { usePageTitle } from "@/lib/page-title";

// Labels section of the settings (/:repo/settings/labels). A placeholder for
// now.
export const Route = createFileRoute("/$repo/_settings/settings/labels")({
  component: RouteComponent,
});

function RouteComponent() {
  usePageTitle("Labels · Settings");
  return (
    <section aria-labelledby="settings-labels" className="flex flex-col gap-4">
      <h2 id="settings-labels" className="text-lg font-semibold">
        Labels
      </h2>
      <div className="border-border text-muted-foreground flex min-h-64 items-center justify-center rounded-lg border border-dashed px-4 text-center text-sm">
        The labels will show here, to add, edit and remove them, and to restrict issues to them.
      </div>
    </section>
  );
}
