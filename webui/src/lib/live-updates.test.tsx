import { ApolloClient, ApolloLink, InMemoryCache } from "@apollo/client";
import { ApolloProvider, createQueryPreloader } from "@apollo/client/react";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { EMPTY, map, of, Subject, throwError } from "rxjs";
import { expect, test, vi } from "vitest";

import { possibleTypes, typePolicies } from "@/lib/apollo";
import { sequentialQueries } from "@/lib/sequential-queries";
import { routeTree } from "@/routeTree.gen";

// Showing a section for the first time loads its routes cold, which takes
// seconds in happy-dom. A test waits up to LOAD_TIMEOUT for each section it
// shows, and shows at most LOADS_PER_TEST: issues, code, issues and code again.
const LOAD_TIMEOUT = 15_000;
const LOADS_PER_TEST = 4;
vi.setConfig({ testTimeout: LOADS_PER_TEST * LOAD_TIMEOUT });

const connections = vi.hoisted(
  () => new Set<(socket: unknown, payload: unknown, retry: boolean) => void>(),
);
vi.mock("graphql-ws", () => ({
  createClient: () => ({
    on(event: string, handler: (socket: unknown, payload: unknown, retry: boolean) => void) {
      expect(event).toBe("connected");
      connections.add(handler);
      return () => {
        connections.delete(handler);
      };
    },
  }),
}));

async function connect(retry: boolean) {
  await act(async () => {
    for (const notify of connections) notify(null, null, retry);
  });
}

// fail is the operation the server fails from the start
async function renderPage(path: string, fail = "") {
  const changes = new Subject<ApolloLink.Result>();
  const requests: string[] = [];
  const server = {
    fail,
    title: "Original",
    label: "first",
    author: "Alice",
    pause: null as { operation: string; resume: Subject<void> } | null,
  };
  const client = new ApolloClient({
    cache: new InMemoryCache({ typePolicies, possibleTypes }),
    link: ApolloLink.from([
      sequentialQueries(),
      new ApolloLink(({ operationName, variables }) => {
        if (operationName === "EntitiesChanged") {
          return variables.type === "BUG" ? changes : EMPTY;
        }
        requests.push(operationName!);
        if (server.fail === operationName) return throwError(() => new Error("offline"));
        const identity = {
          __typename: "Identity",
          id: "alice",
          humanId: "alice",
          displayName: server.author,
          login: "alice",
          name: server.author,
          email: null,
          avatarUrl: null,
          isProtected: false,
        };
        const labels = {
          __typename: "LabelConnection",
          nodes: [
            {
              __typename: "Label",
              name: server.label,
              color: { __typename: "Color", R: 0, G: 0, B: 0 },
            },
          ],
        };
        const count = { __typename: "BugConnection", totalCount: 1 };
        const repository = {
          __typename: "Repository",
          name: String(variables.repo),
          userIdentity: null,
          identity,
          allIdentities: { __typename: "IdentityConnection", nodes: [identity] },
          knownLabels: labels,
          validLabels: labels,
          openCount: count,
          closedCount: count,
          bugs: {
            ...count,
            pageInfo: { __typename: "PageInfo", hasNextPage: false, endCursor: null },
            nodes: [
              {
                __typename: "Bug",
                id: "issue",
                humanId: "abc1234",
                title: server.title,
                status: "OPEN",
                author: identity,
                labels: [],
                createdAt: "2026-01-01T00:00:00Z",
                comments: { __typename: "BugCommentConnection", totalCount: 0 },
              },
            ],
          },
          refs: { __typename: "GitRefConnection", nodes: [] },
          head: { __typename: "GitRef", shortName: "main" },
          tree: [
            { __typename: "GitTreeEntry", name: "README.md", type: "BLOB", hash: server.title },
          ],
          blob: { __typename: "GitBlob", text: server.title },
          lastCommits: [],
          commits: {
            __typename: "GitCommitConnection",
            pageInfo: { __typename: "PageInfo", hasNextPage: false, endCursor: null },
            nodes: [
              {
                __typename: "GitCommit",
                hash: "abc1234",
                shortHash: "abc1234",
                message: server.title,
                authorName: server.author,
                date: "2026-01-01T00:00:00Z",
              },
            ],
          },
        };
        const result = { data: { repository } };
        if (server.pause && operationName === server.pause.operation)
          return server.pause.resume.pipe(map(() => result));
        return of(result);
      }),
    ]),
  });
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
    context: { client, preloadQuery: createQueryPreloader(client) },
  });
  render(
    <ApolloProvider client={client}>
      <RouterProvider router={router} />
    </ApolloProvider>,
  );
  await screen.findByText("Original", {}, { timeout: LOAD_TIMEOUT });
  return { server, changes, requests, router };
}

test.each([
  ["issues", "BugList"],
  ["user/alice", "UserProfile"],
])("reconnecting on %s keeps rows in place until the reader refreshes", async (path, operation) => {
  const { server, requests } = await renderPage(`/project/${path}`);
  await connect(false);
  expect(screen.queryByText("Issues may have changed")).toBeNull();
  server.title = "Updated";
  server.author = "Updated name";
  await connect(true);
  await screen.findByText("Issues may have changed");
  await screen.findAllByText("Updated name");
  expect(screen.getByText("Original")).toBeDefined();
  expect(requests.filter((name) => name === operation)).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  await screen.findByText("Updated");
  expect(screen.queryByText("Issues may have changed")).toBeNull();
  expect(requests.filter((name) => name === operation)).toHaveLength(2);
});

test("failed refreshes leave the list readable and preserve changes received during retry", async () => {
  const { server, changes } = await renderPage("/_/issues");
  const notify = () => act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  notify();
  await screen.findByText("1 issue changed");
  server.fail = "BugList";
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  await screen.findByText("Couldn’t refresh issues");
  expect(screen.getByText("Original")).toBeDefined();
  server.fail = "";
  server.title = "Updated";
  const response = new Subject<void>();
  server.pause = { operation: "BugList", resume: response };
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByText("Refreshing issues…");
  notify();
  response.next();
  response.complete();
  await screen.findByText("Updated");
  await screen.findByText("1 issue changed");
});

test("a failed live refresh can be retried without leaving the page", async () => {
  const { server, changes } = await renderPage("/_/issues");
  server.label = "second";
  server.fail = "RepoLabels";
  act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  await screen.findByText("Couldn’t refresh labels");
  server.fail = "";
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await waitFor(() => expect(screen.queryByText("Couldn’t refresh labels")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("second");
});

test("a live refresh failing again shows its toast again once closed", async () => {
  const { server, changes } = await renderPage("/_/issues");
  server.fail = "RepoLabels";
  const notify = () => act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  notify();
  await screen.findByText("Couldn’t refresh labels");
  // aria-hidden until the toasts are hovered or it has focus, so it has no role
  fireEvent.click(screen.getByLabelText("Close"));
  await waitFor(() => expect(screen.queryByText("Couldn’t refresh labels")).toBeNull());
  notify();
  await screen.findByText("Couldn’t refresh labels");
});

test("re-entering a section reloads filters and branch contents, keeping shared requests scoped", async () => {
  const { server, requests } = await renderPage("/project/issues");
  expect(requests).not.toContain("CodePageRefs");
  const tab = (name: string) => fireEvent.click(screen.getByRole("link", { name }));
  server.title = "First README";
  tab("Code");
  await screen.findByText("First README", {}, { timeout: LOAD_TIMEOUT });
  server.label = "second";
  server.title = "Second list";
  tab("Issues");
  await screen.findByText("Second list", {}, { timeout: LOAD_TIMEOUT });
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("second");
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  server.title = "Second README";
  tab("Code");
  await screen.findByText("Second README", {}, { timeout: LOAD_TIMEOUT });
  for (const name of [
    "RepoLabels",
    "AllIdentities",
    "CodePageRefs",
    "CodePageTree",
    "CodePageReadme",
  ]) {
    expect(
      requests.filter((op) => op === name),
      name,
    ).toHaveLength(2);
  }
  expect(requests.filter((op) => op === "UserIdentity")).toHaveLength(1);
});

test("authors failing to load leave the list readable and can be loaded again", async () => {
  const { server } = await renderPage("/project/issues?q=author%3Aalice", "AllIdentities");
  fireEvent.click(screen.getByRole("button", { name: "Author: alice" }));
  await screen.findByText("Couldn’t load authors");
  server.fail = "";
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByRole("option", { name: /Alice/ });
  expect(screen.queryByText("Couldn’t load authors")).toBeNull();
  expect(screen.getByRole("button", { name: "Author: Alice" })).toBeDefined();
});

test("labels failing to load leave the pages not showing them usable", async () => {
  await renderPage("/project/user/alice", "RepoLabels");
  expect(screen.queryByText("offline")).toBeNull();
});

test("labels failing to load leave the list readable and can be loaded again", async () => {
  const { server } = await renderPage("/project/issues", "RepoLabels");
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("Couldn’t load labels");
  server.fail = "";
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByRole("option", { name: "first" });
  expect(screen.queryByText("Couldn’t load labels")).toBeNull();
});

test("labels failing to reload leave the list readable with the labels loaded before", async () => {
  const { server, requests, router } = await renderPage("/project/issues");
  const labelRequests = () => requests.filter((op) => op === "RepoLabels").length;
  fireEvent.click(screen.getByRole("link", { name: "Settings" }));
  await waitFor(() => expect(screen.queryByText("Original")).toBeNull(), { timeout: LOAD_TIMEOUT });
  server.fail = "RepoLabels";
  server.title = "Updated";
  act(() => router.history.back());
  await screen.findByText("Updated", {}, { timeout: LOAD_TIMEOUT });
  await waitFor(() => expect(labelRequests()).toBe(2));
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByRole("option", { name: "first" });
  expect(screen.queryByText("offline")).toBeNull();
  expect(screen.queryByText("Couldn’t load labels")).toBeNull();
});

test("entering the issues doesn't wait for the labels", async () => {
  const { server } = await renderPage("/project/tree/main");
  const resume = new Subject<void>();
  server.pause = { operation: "RepoLabels", resume };
  server.title = "Listed";
  fireEvent.click(screen.getByRole("link", { name: "Issues" }));
  await screen.findByText("Listed", {}, { timeout: LOAD_TIMEOUT });
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("Loading labels…");
  resume.next();
  resume.complete();
  await screen.findByRole("option", { name: "first" });
  expect(screen.queryByText("Loading labels…")).toBeNull();
});

test("a change while a section reloads is fetched after the reload", async () => {
  const { server, changes, requests } = await renderPage("/project/issues");
  const labelRequests = () => requests.filter((op) => op === "RepoLabels").length;
  fireEvent.click(screen.getByRole("link", { name: "Settings" }));
  await waitFor(() => expect(screen.queryByText("Original")).toBeNull(), {
    timeout: LOAD_TIMEOUT,
  });
  const resume = new Subject<void>();
  server.pause = { operation: "RepoLabels", resume };
  fireEvent.click(screen.getByRole("link", { name: "Issues" }));
  await screen.findByText("Original", {}, { timeout: LOAD_TIMEOUT });
  await waitFor(() => expect(labelRequests()).toBe(2));
  // what the paused request answers predates the change
  server.pause = null;
  server.label = "second";
  act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  resume.next();
  resume.complete();
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("second");
  expect(labelRequests()).toBe(3);
});

test("a change while the list reloads stays announced after the reload", async () => {
  const { server, changes, router } = await renderPage("/project/issues");
  fireEvent.click(screen.getByRole("link", { name: "Settings" }));
  await waitFor(() => expect(screen.queryByText("Original")).toBeNull(), { timeout: LOAD_TIMEOUT });
  const resume = new Subject<void>();
  server.pause = { operation: "BugList", resume };
  act(() => router.history.back());
  await screen.findByText("Original", {}, { timeout: LOAD_TIMEOUT });
  // what the paused request answers predates the change
  server.pause = null;
  server.title = "Updated";
  act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  await screen.findByText("1 issue changed");
  await act(async () => {
    resume.next();
    resume.complete();
  });
  await waitFor(() => expect(router.state.isLoading).toBe(false));
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  await screen.findByText("Updated");
  expect(screen.queryByRole("button", { name: "Refresh" })).toBeNull();
});

test("refreshing a list while another one loads leaves the other one's changes announced", async () => {
  const { server, changes, requests, router } = await renderPage("/project/issues");
  const listRequests = () => requests.filter((op) => op === "BugList").length;
  const resume = new Subject<void>();
  server.pause = { operation: "BugList", resume };
  server.title = "Other list";
  act(() => void router.navigate({ href: "/project/issues?q=status%3Aclosed" }));
  await waitFor(() => expect(listRequests()).toBe(2));
  server.pause = null;
  act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  server.fail = "BugList";
  fireEvent.click(await screen.findByRole("button", { name: "Refresh" }));
  await screen.findByText("Couldn’t refresh issues");
  expect(screen.getByText("Original")).toBeDefined();
  await act(async () => {
    resume.next();
    resume.complete();
  });
  await screen.findByText("Other list");
  await screen.findByText("1 issue changed");
  expect(screen.queryByText("Couldn’t refresh issues")).toBeNull();
});

test("going straight back to a repository reloads what its pages share", async () => {
  const { server, router } = await renderPage("/one/issues");
  const open = (repo: string) => act(() => router.navigate({ href: `/${repo}/issues` }));
  await open("two");
  server.label = "second";
  await open("one");
  fireEvent.click(await screen.findByRole("button", { name: "Labels" }));
  await screen.findByText("second");
});

test("the toast of a failed refresh goes away with what it was about", async () => {
  const { server, router } = await renderPage("/project/user/alice");
  const open = (id: string) => act(() => router.navigate({ href: `/project/user/${id}` }));
  const toast = () => screen.queryByText("Couldn’t refresh this profile");
  server.fail = "ProfileIdentity";
  await connect(true);
  await waitFor(() => expect(toast()).not.toBeNull());
  server.fail = "";
  await open("bob");
  await waitFor(() => expect(toast()).toBeNull());

  // nor does a refresh failing after leaving show one
  const resume = new Subject<void>();
  server.pause = { operation: "ProfileIdentity", resume };
  await connect(true);
  server.pause = null;
  await open("carol");
  resume.error(new Error("offline"));
  await act(() => new Promise((resolve) => setTimeout(resolve)));
  expect(toast()).toBeNull();
});

test.each(["tree/main", "commits/main"])(
  "going back to %s shows what was loaded while it reloads",
  async (path) => {
    const { server, router } = await renderPage(`/project/${path}`);
    fireEvent.click(screen.getByRole("link", { name: "Settings" }));
    await waitFor(() => expect(screen.queryByText("Original")).toBeNull(), {
      timeout: LOAD_TIMEOUT,
    });
    const resume = new Subject<void>();
    const operation = path.startsWith("tree") ? "CodePageReadme" : "CommitList";
    server.pause = { operation, resume };
    server.title = "Updated";
    act(() => router.history.back());
    await screen.findByText("Original", {}, { timeout: LOAD_TIMEOUT });
    resume.next();
    resume.complete();
    await screen.findByText("Updated");
  },
);

test("changes during a live refresh cause one follow-up request", async () => {
  const { server, changes, requests } = await renderPage("/project/issues");
  const resume = new Subject<void>();
  server.pause = { operation: "RepoLabels", resume };
  const notify = () => act(() => changes.next({ data: { entitiesChanged: [{ id: "issue" }] } }));
  notify();
  await screen.findByText("1 issue changed");
  server.label = "latest";
  notify();
  notify();
  server.pause = null;
  resume.next();
  resume.complete();
  fireEvent.click(screen.getByRole("button", { name: "Labels" }));
  await screen.findByText("latest");
  expect(requests.filter((op) => op === "RepoLabels")).toHaveLength(3);
});
