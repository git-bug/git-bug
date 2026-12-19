import { createFileRoute, Outlet } from "@tanstack/react-router";

import { EntityType } from "@/__generated__/enums";
import { useAuth, USER_IDENTITY_QUERY } from "@/lib/auth";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";

export const Route = createFileRoute("/$repo")({
  component: RepositoryLayout,
  loader: async ({ params: { repo }, context: { client } }) => {
    await client.query({
      query: USER_IDENTITY_QUERY,
      variables: { repo },
      fetchPolicy: "network-only",
    });
  },
});

function RepositoryLayout() {
  const { repo } = Route.useParams();
  const { user } = useAuth(repo);
  const refresh = useRefetch(USER_IDENTITY_QUERY, { repo }, "your identity");
  useEntitiesChanged(repo, EntityType.Identity, user ? [user.id] : [], refresh);
  return <Outlet />;
}
