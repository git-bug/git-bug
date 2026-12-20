import { useQuery } from "@apollo/client/react";

import { graphql } from "@/__generated__/gql";

export const REPO_LABELS_QUERY = graphql(`
  query RepoLabels($repo: String!) {
    repository(ref: $repo) {
      name
      validLabels {
        nodes {
          name
          color {
            R
            G
            B
          }
          ...LabelFields
        }
      }
      knownLabels {
        nodes {
          name
          color {
            R
            G
            B
          }
          ...LabelFields
        }
      }
    }
  }
`);

// Returns the labels of the repository, undefined until loaded: the valid ones,
// which may be added to a bug, and the known ones, which bugs can be searched
// by. onRetry loads them again, and is given when loading them failed. The
// issues layout fetches them on entry and on changes; if that fails, the cached
// ones stay.
export function useRepoLabels(repo: string) {
  const { data, error, refetch } = useQuery(REPO_LABELS_QUERY, { variables: { repo } });
  return {
    validLabels: data?.repository?.validLabels.nodes,
    knownLabels: data?.repository?.knownLabels.nodes,
    onRetry:
      error && !data
        ? () => {
            // a failure shows as error again
            refetch().catch(() => {});
          }
        : undefined,
  };
}
