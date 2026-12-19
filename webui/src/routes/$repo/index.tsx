// /$repo index — redirects to the tree view with the default ref.

import { createFileRoute, redirect } from "@tanstack/react-router";

import { graphql } from "@/__generated__/gql";

const HEAD_QUERY = graphql(`
  query CodePageHead($repo: String!) {
    repository(ref: $repo) {
      name
      head {
        shortName
      }
    }
  }
`);

export const Route = createFileRoute("/$repo/")({
  beforeLoad: async ({ params: { repo }, context: { client } }) => {
    const { data } = await client.query({
      query: HEAD_QUERY,
      variables: { repo },
      fetchPolicy: "network-only",
    });
    const refName = data?.repository?.head?.shortName ?? "master";

    throw redirect({
      to: "/$repo/tree/$ref/$",
      params: { repo, ref: refName, _splat: "" },
    });
  },
});
