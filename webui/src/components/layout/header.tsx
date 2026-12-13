// Sticky top navigation bar, spanning the whole window. Adapts based on whether
// we're on the repo picker page (root) or inside a specific repo:
//   - Root: shows logo only, no Code/Issues/Boards/Settings links
//   - Repo: shows Code + Issues + Boards + Settings nav links scoped to the current repo slug

import { Link, useParams, useRouterState } from "@tanstack/react-router";
import { Check, Contrast, Plus } from "lucide-react";

import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { buttonVariants } from "@/components/ui/button";
import { ButtonLink } from "@/components/ui/button-link";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { useAuth } from "@/lib/auth";
import { useTheme, THEMES } from "@/lib/theme";
import { cn } from "@/lib/utils";

import { Logo } from "./logo";

export function Header() {
  const { user } = useAuth();
  const { theme, setTheme } = useTheme();

  // Detect if we're inside a /$repo route and grab the slug.
  const params = useParams({ strict: false });
  const repo = params.repo ?? null;

  return (
    <header className="border-border bg-background/95 sticky top-0 z-50 border-b backdrop-blur">
      <div className="flex flex-wrap items-center gap-x-3 px-4 sm:flex-nowrap sm:gap-x-4 md:gap-x-6">
        {/* Logo always goes to the repo picker root */}
        <Link
          to="/"
          className="text-foreground flex h-14 shrink-0 items-center gap-2 font-semibold"
        >
          <Logo aria-hidden="true" className="size-5" />
          <span>git-bug</span>
        </Link>

        {/* Repo-scoped nav links — only shown when inside a repo */}
        {repo && <RepoNav repo={repo} />}

        <div className="ml-auto flex items-center gap-2">
          {/* Theme picker */}
          <Popover>
            <PopoverTrigger
              className={cn(buttonVariants({ variant: "ghost", size: "icon-sm" }))}
              aria-label="Change theme"
              title="Change theme"
            >
              <Contrast className="size-4" />
            </PopoverTrigger>
            <PopoverContent side="bottom" align="end" className="w-40 gap-0 p-1">
              <PopoverTitle className="sr-only">Change theme</PopoverTitle>
              <fieldset>
                <legend className="sr-only">Theme</legend>
                {THEMES.map(({ value, label, bg }) => (
                  <label
                    key={value}
                    className={cn(
                      "flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm transition-colors select-none has-focus-visible:outline-2 has-focus-visible:outline-ring",
                      theme === value
                        ? "bg-accent text-accent-foreground"
                        : "text-foreground hover:bg-accent hover:text-accent-foreground",
                    )}
                  >
                    <input
                      type="radio"
                      name="theme"
                      value={value}
                      checked={theme === value}
                      onChange={() => setTheme(value)}
                      className="sr-only"
                    />
                    <span
                      className="ring-foreground/20 size-3.5 shrink-0 rounded-sm ring-1"
                      style={{ backgroundColor: bg }}
                    />
                    {label}
                    {theme === value && <Check className="ml-auto size-3 shrink-0" />}
                  </label>
                ))}
              </fieldset>
            </PopoverContent>
          </Popover>

          {user && repo && (
            <>
              <ButtonLink to="/$repo/issues/new" params={{ repo }} size="sm">
                <Plus className="size-4" />
                New issue
              </ButtonLink>
              <Link
                to="/$repo/user/$id"
                params={{ repo, id: user.humanId }}
                search={{ status: "open" as const, after: "" }}
              >
                <span className="sr-only">{`View profile of ${user.displayName}`}</span>
                <Avatar aria-hidden="true" className="size-7">
                  <AvatarImage src={user.avatarUrl ?? undefined} alt={user.displayName} />
                  <AvatarFallback className="text-xs">
                    {user.displayName.slice(0, 2).toUpperCase()}
                  </AvatarFallback>
                </Avatar>
              </Link>
            </>
          )}
        </div>
      </div>
    </header>
  );
}

// Match only exact URLs automatically. The route section also marks the
// current tab on nested pages and after redirects.
const navLinkProps = {
  activeOptions: { exact: true },
  className:
    "flex-auto rounded-md px-2 py-2 text-center text-sm font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground aria-[current=page]:bg-accent aria-[current=page]:text-accent-foreground sm:flex-none sm:px-3 sm:py-1.5",
};

export function RepoNav({ repo }: { repo: string }) {
  const section = useRouterState({
    select: (s) => s.matches.find((m) => m.staticData.section)?.staticData.section,
  });

  return (
    <nav
      aria-label="Repository"
      className="order-last flex w-full min-w-0 items-center gap-1 overflow-x-auto pb-2 sm:order-none sm:w-auto sm:py-1"
    >
      <Link
        to="/$repo"
        params={{ repo }}
        aria-current={section === "code" ? "page" : undefined}
        {...navLinkProps}
      >
        Code
      </Link>
      <Link
        to="/$repo/issues"
        params={{ repo }}
        search={{ q: "status:open", after: "" }}
        aria-current={section === "issues" ? "page" : undefined}
        {...navLinkProps}
      >
        Issues
      </Link>
      <Link
        to="/$repo/boards"
        params={{ repo }}
        search={section === "boards" ? {} : { open: "last" }}
        aria-current={section === "boards" ? "page" : undefined}
        {...navLinkProps}
      >
        Boards
      </Link>
      <Link
        to="/$repo/settings"
        params={{ repo }}
        aria-current={section === "settings" ? "page" : undefined}
        {...navLinkProps}
      >
        Settings
      </Link>
    </nav>
  );
}
