import type { ResultOf } from "@graphql-typed-document-node/core";
import { createFileRoute } from "@tanstack/react-router";

import { graphql } from "@/__generated__/gql";
import { USER_IDENTITY_QUERY } from "@/lib/auth";

export const REFS_QUERY = graphql(`
  query CodePageRefs($repo: String!) {
    repository(ref: $repo) {
      name
      head {
        shortName
      }
      refs {
        ...RefSelectorRefs
      }
    }
  }
`);

export type RefsQueryData = ResultOf<typeof REFS_QUERY>;

export const Route = createFileRoute("/$repo")({
  beforeLoad: ({ params: { repo }, context: { preloadQuery } }) => {
    // Preload refs once for the entire repo — shared by code browser,
    // and used for the /$repo → tree redirect.
    const refsRef = preloadQuery(REFS_QUERY, {
      variables: { repo },
    });

    return { refsRef };
  },
  loader: async ({ params: { repo }, context: { preloadQuery } }) => {
    const identity = preloadQuery(USER_IDENTITY_QUERY, { variables: { repo } });
    await preloadQuery.toPromise(identity);
  },
});
