import { ApolloClient, ApolloLink, InMemoryCache } from "@apollo/client";
import { ApolloProvider, createQueryPreloader } from "@apollo/client/react";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { EMPTY, of } from "rxjs";
import { afterEach, expect, test } from "vitest";
import { page } from "vitest/browser";

// oxlint-disable-next-line import/no-unassigned-import -- measure the production layout
import "@/index.css";
import { possibleTypes, typePolicies } from "@/lib/apollo";
import { routeTree } from "@/routeTree.gen";

afterEach(cleanup);

const author = {
  __typename: "Identity",
  id: "author",
  humanId: "alice",
  displayName: "Alice",
  login: "alice",
  name: "Alice",
  email: null,
  avatarUrl: null,
};
const labels = [
  {
    __typename: "Label",
    name: "long-label".repeat(8),
    color: { __typename: "Color", R: 80, G: 20, B: 150 },
  },
];
const createdAt = "2026-01-01T00:00:00Z";
const bug = {
  __typename: "Bug",
  id: "issue",
  humanId: "abc1234",
  title: "LongTitle".repeat(12),
  status: "OPEN",
  author,
  labels,
  createdAt,
  lastEdit: createdAt,
  comments: { __typename: "BugCommentConnection", totalCount: 1 },
  participants: { __typename: "IdentityConnection", nodes: [author] },
  timeline: {
    __typename: "BugTimelineItemConnection",
    nodes: [
      {
        __typename: "BugCreateTimelineItem",
        id: "comment",
        author,
        createdAt,
        lastEdit: createdAt,
        edited: false,
        history: [],
        message: "LongComment".repeat(15),
      },
    ],
  },
};
const repository = {
  __typename: "Repository",
  userIdentity: author,
  head: null,
  refs: { __typename: "GitRefConnection", nodes: [] },
  knownLabels: { __typename: "LabelConnection", nodes: labels },
  validLabels: { __typename: "LabelConnection", nodes: labels },
  allIdentities: bug.participants,
  bug,
  bugs: {
    __typename: "BugConnection",
    nodes: [bug],
    totalCount: 1200,
    pageInfo: { __typename: "PageInfo", hasNextPage: true, endCursor: "next" },
  },
  openCount: { __typename: "BugConnection", totalCount: 1200 },
  closedCount: { __typename: "BugConnection", totalCount: 1200 },
};

async function renderIssues(path: string) {
  await page.viewport(320, 800);
  const name = path.split("/")[1];
  const edits: unknown[] = [];
  const client = new ApolloClient({
    cache: new InMemoryCache({ typePolicies, possibleTypes }),
    link: new ApolloLink(({ operationName, variables }) => {
      if (operationName === "EntitiesChanged") return EMPTY;
      if (operationName === "BugEditComment") {
        edits.push(variables.input);
        return of({ data: { bugEditComment: { bug: { __typename: "Bug", id: bug.id } } } });
      }
      // Like a multi-repository server, never fall back to an implicit default.
      return of({ data: { repository: variables.repo === name ? { ...repository, name } : null } });
    }),
  });
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
    context: { preloadQuery: createQueryPreloader(client) },
  });
  render(
    <ApolloProvider client={client}>
      <RouterProvider router={router} />
    </ApolloProvider>,
  );
  await screen.findByText(bug.title, {}, { timeout: 15000 });
  await document.fonts.ready;
  return edits;
}

function expectFits() {
  expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth);
}

test.each(["_", "project"])(
  "timeline links and edits address the same repository on /%s",
  async (repo) => {
    const edits = await renderIssues(`/${repo}/issues/abc1234`);
    const profile = document.querySelector<HTMLAnchorElement>("#timeline-comment a");
    expect(profile?.pathname).toBe(`/${repo}/user/alice`);

    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Edit comment" }), {
      target: { value: "Updated" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => {
      expect(edits).toEqual([{ targetPrefix: "comment", message: "Updated", repoRef: repo }]);
    });
  },
);

test("issue list fits a phone and the open label filter follows the toolbar on resize", async () => {
  await renderIssues("/_/issues");
  expectFits();
  const trigger = screen.getByRole("button", { name: "Labels" });
  fireEvent.click(trigger);
  const popup = screen.getByRole("dialog", { name: "Labels" });
  await waitFor(() => {
    const rect = popup.getBoundingClientRect();
    expect(rect.top).toBeGreaterThanOrEqual(trigger.getBoundingClientRect().bottom);
    expect(rect.left).toBeGreaterThanOrEqual(0);
    expect(rect.right).toBeLessThanOrEqual(window.innerWidth);
  });
  await page.viewport(980, 600);
  await waitFor(() => {
    const rect = popup.getBoundingClientRect();
    expect(Math.abs(rect.right - trigger.getBoundingClientRect().right)).toBeLessThan(2);
  });
});

test("long issue content and title editing fit a phone", async () => {
  await renderIssues("/_/issues/abc1234");
  await screen.findByText(bug.timeline.nodes[0]!.message);
  expectFits();
  fireEvent.click(screen.getByTitle("Edit title"));
  expect(screen.getByRole("textbox", { name: "Issue title" })).toBeDefined();
  expectFits();
});
