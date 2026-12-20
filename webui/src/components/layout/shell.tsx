import { Outlet, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef } from "react";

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

  const main = useRef<HTMLElement>(null);
  const pathname = useRouterState({ select: (s) => s.resolvedLocation?.pathname });
  const previous = useRef(pathname);

  useEffect(() => {
    const from = previous.current;
    previous.current = pathname;
    // Leave initial loads, filter changes and existing focus (for example
    // an autofocused input or the board switcher) alone.
    if (!from || !pathname || from === pathname) return;
    const active = document.activeElement;
    if (active === document.body || active?.closest("header")) {
      main.current?.focus({ preventScroll: true });
    }
  }, [pathname]);

  return (
    <Toasts>
      <div className="bg-background min-h-screen font-sans">
        <a
          href="#main-content"
          className="focus:bg-background focus:text-foreground focus:ring-ring sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[60] focus:rounded-md focus:px-4 focus:py-2 focus:ring-2"
        >
          Skip to content
        </a>
        <Header />
        <main
          id="main-content"
          ref={main}
          tabIndex={-1}
          aria-labelledby="page-title"
          className={cn(
            "mx-auto px-4 py-6 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
            !fullWidth && "max-w-screen-xl",
          )}
        >
          <Outlet />
        </main>
      </div>
    </Toasts>
  );
}
