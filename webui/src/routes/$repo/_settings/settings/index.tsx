import { createFileRoute, redirect } from "@tanstack/react-router";

// /$repo/settings shows the first section.
export const Route = createFileRoute("/$repo/_settings/settings/")({
  beforeLoad: ({ params: { repo } }) => {
    throw redirect({ to: "/$repo/settings/labels", params: { repo } });
  },
});
