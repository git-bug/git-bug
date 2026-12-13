import { createFileRoute, Link, Outlet } from "@tanstack/react-router";

// Pathless layout route for the settings of a repository: the sections listed
// on the left, the one shown on the right. A section is listed once it has
// something to set.
export const Route = createFileRoute("/$repo/_settings")({
  staticData: { section: "settings" },
  component: SettingsLayout,
});

const sectionLinkBase = "block rounded-md px-3 py-1.5 text-sm font-medium transition-colors";
const sectionLinkActive = "bg-accent text-accent-foreground";
const sectionLinkInactive = "text-muted-foreground hover:bg-accent hover:text-accent-foreground";

function SettingsLayout() {
  const { repo } = Route.useParams();

  return (
    <div>
      <h1 className="mb-6 text-xl font-semibold">Settings</h1>
      <div className="flex flex-col gap-6 md:flex-row md:gap-8">
        <nav aria-label="Settings sections" className="md:w-48 md:shrink-0">
          <ul className="flex flex-col gap-0.5">
            <li>
              <Link
                to="/$repo/settings/labels"
                params={{ repo }}
                className={sectionLinkBase}
                activeProps={{ className: sectionLinkActive }}
                inactiveProps={{ className: sectionLinkInactive }}
              >
                Labels
              </Link>
            </li>
          </ul>
        </nav>
        <div className="min-w-0 flex-1">
          <Outlet />
        </div>
      </div>
    </div>
  );
}
