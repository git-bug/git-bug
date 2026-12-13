// /$repo index — redirects to the tree view with the default ref.
// The refs are already being preloaded by $repo.tsx beforeLoad, so we
// use client.query() which will hit the Apollo cache.

import { createFileRoute, redirect } from "@tanstack/react-router";

import { client } from "@/lib/apollo";
import { REFS_QUERY } from "@/routes/$repo";

export const Route = createFileRoute("/$repo/")({
  beforeLoad: async ({ params: { repo } }) => {
    const { data } = await client.query({
      query: REFS_QUERY,
      variables: { repo },
    });
    const refName = data?.repository?.head?.shortName ?? "master";

    throw redirect({
      to: "/$repo/tree/$ref/$",
      params: { repo, ref: refName, _splat: "" },
    });
  },
});
