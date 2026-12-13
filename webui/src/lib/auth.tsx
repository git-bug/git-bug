// auth.tsx — current user hook for the webui.
//
// The UserIdentity query is preloaded in the repository route loader and consumed
// via useSuspenseQuery, so useAuth() always returns a resolved user.

import { skipToken, useSuspenseQuery } from "@apollo/client/react";

import { graphql } from "@/__generated__/gql";

export const USER_IDENTITY_QUERY = graphql(`
  query UserIdentity($repo: String!) {
    repository(ref: $repo) {
      name
      userIdentity {
        ...IdentitySummary
        id
        humanId
        displayName
        avatarUrl
        name
        email
        login
      }
    }
  }
`);

// The header is also shown on the repository picker, without a selected repo.
export function useAuth(repo: string | undefined) {
  const { data } = useSuspenseQuery(
    USER_IDENTITY_QUERY,
    repo ? { variables: { repo } } : skipToken,
  );
  return { user: repo ? (data?.repository?.userIdentity ?? null) : null };
}
