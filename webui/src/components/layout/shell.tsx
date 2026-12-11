import { Outlet, useRouterState } from "@tanstack/react-router";

import { Toasts } from "@/components/ui/toast";
import { cn } from "@/lib/utils";

import { Header } from "./header";

declare module "@tanstack/react-router" {
  interface StaticDataRouteOption {
    section?: "code" | "issues" | "boards" | "settings";
    // the page takes the whole width of the window, instead of a centered column
    fullWidth?: boolean;
  }
}

// Top-level page wrapper used as the root layout in App.tsx. Renders the
// Header above the current route's page component via <Outlet>, and the
// toasts of every page.  The header spans the window on every page, so it
// stays put; the page is a centered column, or takes the whole window when a
// route of the page sets fullWidth.
export function Shell() {
  const fullWidth = useRouterState({
    select: (s) => s.matches.some((m) => m.staticData.fullWidth),
  });

  return (
    <Toasts>
      <div className="bg-background min-h-screen font-sans">
        <Header />
        <main className={cn("mx-auto px-4 py-6", !fullWidth && "max-w-screen-xl")}>
          <Outlet />
        </main>
      </div>
    </Toasts>
  );
}
