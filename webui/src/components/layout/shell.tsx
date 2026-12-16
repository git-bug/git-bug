import { Outlet } from "@tanstack/react-router";

import { Toasts } from "@/components/ui/toast";

import { Header } from "./header";

// Top-level page wrapper used as the root layout in App.tsx. Renders the
// Header above the current route's page component via <Outlet>, and the
// toasts of every page.
//
// A page with data-full-page gets the whole width of the window, and exactly the
// height left below the header, for its own parts to scroll.
export function Shell() {
  return (
    <Toasts>
      <div className="bg-background min-h-screen font-sans has-data-full-page:flex has-data-full-page:h-dvh has-data-full-page:min-h-0 has-data-full-page:flex-col">
        <Header />
        <main className="mx-auto max-w-screen-xl px-4 py-6 has-data-full-page:min-h-0 has-data-full-page:w-full has-data-full-page:max-w-none has-data-full-page:flex-1">
          <Outlet />
        </main>
      </div>
    </Toasts>
  );
}
