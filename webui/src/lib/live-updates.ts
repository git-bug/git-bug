// Fetch mutable data from the network on entry. While mounted, a view either
// refreshes its current query on changes, or offers to refresh a list so its
// rows don't move under the reader. A reconnect means we may have missed changes.

import type { ApolloClient, OperationVariables, TypedDocumentNode } from "@apollo/client";
import { useApolloClient, useSubscription } from "@apollo/client/react";
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";

import type { EntityType } from "@/__generated__/enums";
import { graphql } from "@/__generated__/gql";
import { toastManager } from "@/components/ui/toast";
import { onReconnect } from "@/lib/apollo";

const ENTITIES_CHANGED_SUBSCRIPTION = graphql(`
  subscription EntitiesChanged($repo: String!, $type: EntityType!, $ids: [ID!]) {
    entitiesChanged(repoRef: $repo, type: $type, ids: $ids) {
      id
    }
  }
`);

// Calls onChange with the ids of the entities of the type that changed, all of
// them or only those given by ids, at most once per second.
export function useEntitiesChanged(
  repo: string,
  type: EntityType,
  ids: string[] | null,
  onChange: (ids: string[]) => void,
) {
  useSubscription(ENTITIES_CHANGED_SUBSCRIPTION, {
    variables: { repo, type, ids },
    skip: ids?.length === 0,
    ignoreResults: true,
    onData: ({ data }) => {
      onChange(data.data?.entitiesChanged.map((change) => change.id) ?? []);
    },
  });
}

// Fetches query into the cache, which updates every view reading it. It always
// sends a request: one already in flight, like a loader's, may predate the
// change that led here. sequentialQueries keeps their responses in order.
function fetchIntoCache<V extends OperationVariables>(
  client: ApolloClient,
  query: TypedDocumentNode<unknown, V>,
  variables: V,
) {
  return client.query({
    query,
    variables,
    fetchPolicy: "network-only",
    context: { queryDeduplication: false },
  });
}

// Returns a stable function running fetch, one at a time, while mounted. A call
// while a fetch runs queues a single one more, as the running one may predate
// the change. settle gets whether the last fetch failed, once none is queued,
// and the function to retry it. target identifies what fetch fetches: when it
// changes, a fetch still running or failed for the previous one runs again.
function useRefreshQueue(
  target: string,
  fetch: () => Promise<unknown>,
  settle: (failed: boolean, retry: () => void) => void,
) {
  const status = useRef<"idle" | "running" | "queued" | "failed" | "unmounted">("idle");
  // the function returned never changes, so it calls the fetch and settle of
  // the last render: the variables they use may have changed since
  const latest = useRef({ fetch, settle });
  useLayoutEffect(() => {
    latest.current = { fetch, settle };
  });
  // once unmounted nothing runs or settles, as the caller's view is gone;
  // mounting again, as StrictMode does, makes it usable again
  useEffect(() => {
    status.current = "idle";
    return () => {
      status.current = "unmounted";
    };
  }, []);

  const run = useCallback(function run() {
    if (status.current === "unmounted") return;
    if (status.current === "running" || status.current === "queued") {
      status.current = "queued";
      return;
    }
    status.current = "running";
    function finish(failed: boolean) {
      if (status.current === "unmounted") return;
      const queued = status.current === "queued";
      status.current = failed ? "failed" : "idle";
      if (queued) run();
      else latest.current.settle(failed, run);
    }
    void latest.current.fetch().then(
      () => finish(false),
      () => finish(true),
    );
  }, []);

  const lastTarget = useRef(target);
  useEffect(() => {
    if (lastTarget.current === target) return;
    lastTarget.current = target;
    if (status.current === "running" || status.current === "failed") run();
  }, [target, run]);

  return run;
}

// Returns a stable function fetching query with variables, the ones on screen,
// into the cache, which updates every view reading them. It also runs when the
// websocket reconnects, as changes may have been missed meanwhile. A failure
// leaves the views as they were and shows a toast "Couldn’t refresh
// <description>" with Retry, until a refresh succeeds, the variables change or
// the caller unmounts.
// The request is separate from the views' own queries, so that a failure
// doesn't reach their Suspense readers.
export function useRefetch<V extends OperationVariables>(
  query: TypedDocumentNode<unknown, V>,
  variables: V,
  description: string,
) {
  const client = useApolloClient();
  const target = JSON.stringify(variables);
  const id = useId() + target;
  const refresh = useRefreshQueue(
    target,
    () => fetchIntoCache(client, query, variables),
    (failed, retry) => {
      if (!failed) {
        toastManager.close(id);
        return;
      }
      // the same id updates the toast shown, or shows it again once closed
      toastManager.add({
        id,
        title: `Couldn’t refresh ${description}`,
        timeout: 0,
        actionProps: { children: "Retry", onClick: retry },
      });
    },
  );
  useEffect(() => onReconnect(refresh), [refresh]);
  useEffect(() => () => toastManager.close(id), [id]);
  return refresh;
}

interface Changes {
  // When each entity last changed, by id.
  changedAt: ReadonlyMap<string, number>;
  // When changes may last have been missed, as the websocket was down.
  missedAt: number;
}

// Collects the entities of the type that changed since requestedAt, when the
// list on screen was requested, for the lists that offer a refresh rather than
// moving under the reader. Returns the props of ChangesBanner: the number of
// changes, null once a reconnect makes it unknown, and onRefresh, which fetches
// query with variables, the ones of the list, into the cache, updating the list.
// Times are those of performance.now().
export function usePendingChanges<V extends OperationVariables & { repo: string }>(
  type: EntityType,
  query: TypedDocumentNode<unknown, V>,
  variables: V,
  requestedAt: number,
) {
  const client = useApolloClient();
  const target = JSON.stringify(variables);
  const [changes, setChanges] = useState<Changes>({ changedAt: new Map(), missedAt: -Infinity });
  const [lastRefresh, setLastRefresh] = useState<{
    target: string;
    requestedAt: number;
    status: "loading" | "done" | "failed";
  } | null>(null);

  useEntitiesChanged(variables.repo, type, null, (ids) => {
    const now = performance.now();
    setChanges((prev) => ({
      ...prev,
      changedAt: new Map([...prev.changedAt, ...ids.map((id) => [id, now] as const)]),
    }));
  });
  useEffect(
    () => onReconnect(() => setChanges((prev) => ({ ...prev, missedAt: performance.now() }))),
    [],
  );

  // The last refresh says nothing of another list, like the next page, nor of
  // the same list requested again since.
  const refresh =
    lastRefresh?.target === target && lastRefresh.requestedAt > requestedAt ? lastRefresh : null;
  const shownSince = refresh?.requestedAt ?? requestedAt;
  const changed = [...changes.changedAt.values()].filter((time) => time >= shownSince);

  function onRefresh() {
    const started = performance.now();
    function settle(status: "loading" | "done" | "failed") {
      setLastRefresh((prev) =>
        prev && prev.requestedAt > started ? prev : { target, requestedAt: started, status },
      );
    }
    settle("loading");
    void fetchIntoCache(client, query, variables).then(
      () => settle("done"),
      () => settle("failed"),
    );
  }

  return {
    count: changes.missedAt >= shownSince ? null : changed.length,
    failed: refresh?.status === "failed",
    refreshing: refresh?.status === "loading",
    onRefresh,
  };
}
