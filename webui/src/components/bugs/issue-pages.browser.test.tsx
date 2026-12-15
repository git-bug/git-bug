import { ApolloClient, ApolloLink, InMemoryCache } from "@apollo/client";
import { ApolloProvider, createQueryPreloader } from "@apollo/client/react";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { EMPTY, of, Subject, throwError } from "rxjs";
import { afterEach, expect, test } from "vitest";
import { page } from "vitest/browser";

// oxlint-disable-next-line import/no-unassigned-import -- measure the production layout
import "@/index.css";
import { possibleTypes, typePolicies } from "@/lib/apollo";
import { routeTree } from "@/routeTree.gen";

import { ACTIVITY_PAGE_SIZE } from "./issue-detail";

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

// Serve the same cursor ranges as the timeline connection. In particular,
// totalCount still includes everything outside the requested range.
function thread(length: number, participants = 1) {
  const events = [
    bug.timeline.nodes[0]!,
    ...Array.from({ length: length - 1 }, (_, index) => ({
      __typename: "BugSetTitleTimelineItem",
      author: { ...author, id: "bob", displayName: "Bob", humanId: "bob" },
      id: `event-${index + 1}`,
      date: createdAt,
      title: `Title ${index + 1}`,
      was: "Old title",
    })),
  ];
  const people = Array.from({ length: participants }, (_, index) =>
    index === 0
      ? author
      : { ...author, id: `p${index}`, humanId: `p${index}`, displayName: `User ${index}` },
  );
  const changes = new Subject<ApolloLink.Result>();
  const ranges: { start: number; end: number }[] = [];
  return {
    events,
    changes,
    ranges,
    fail: false,
    read(variables: Record<string, unknown>) {
      const before =
        typeof variables.before === "string" ? Number(variables.before.slice(1)) : events.length;
      const after = typeof variables.after === "string" ? Number(variables.after.slice(1)) + 1 : 0;
      const end =
        typeof variables.first === "number" ? Math.min(before, after + variables.first) : before;
      const start = Math.max(after, typeof variables.last === "number" ? end - variables.last : 0);
      ranges.push({ start, end });
      const connection = (from: number, to: number) => ({
        __typename: "BugTimelineItemConnection",
        nodes: events.slice(from, to),
        totalCount: events.length,
        pageInfo: { __typename: "PageInfo", startCursor: `c${from}`, endCursor: `c${to - 1}` },
      });
      return {
        ...bug,
        participants: { ...bug.participants, nodes: people },
        opening:
          typeof variables.openingSize === "number"
            ? connection(0, Math.min(events.length, variables.openingSize))
            : undefined,
        boundary: connection(Math.max(before - Number(variables.boundarySize), 0), before),
        timeline: connection(start, end),
      };
    },
  };
}

async function renderIssues(path: string, issue = thread(1)) {
  await page.viewport(320, 800);
  const name = path.split("/")[1];
  const edits: unknown[] = [];
  const client = new ApolloClient({
    cache: new InMemoryCache({ typePolicies, possibleTypes }),
    link: new ApolloLink(({ operationName, variables }) => {
      if (operationName === "EntitiesChanged") {
        return variables.type === "BUG" && variables.ids ? issue.changes : EMPTY;
      }
      if (operationName === "BugDetail" || operationName === "HiddenActivity") {
        if (issue.fail) return throwError(() => new Error("offline"));
        const detail = { ...repository, name, bug: issue.read(variables) };
        return of({ data: { repository: variables.repo === name ? detail : null } });
      }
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
    context: { client, preloadQuery: createQueryPreloader(client) },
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

test.each([
  [21, "Show 1 more participant"],
  [32, "Show 12 more participants"],
] as const)(
  "expanding %i participants focuses the first newly visible profile",
  async (count, label) => {
    await renderIssues("/_/issues/abc1234", thread(1, count));
    expect(screen.getByTitle("User 19")).toBeDefined();
    expect(screen.queryByTitle("User 20")).toBeNull();
    const expand = screen.getByRole("button", { name: label });
    expand.focus();
    fireEvent.click(expand);
    expect(document.activeElement).toBe(screen.getByTitle("User 20"));
    expect(screen.getByTitle(`User ${count - 1}`)).toBeDefined();
    expect(screen.queryByRole("button", { name: label })).toBeNull();
    expectFits();
  },
);

test("a long issue opens at both ends, fills only the gap and stays expanded on updates", async () => {
  const issue = thread(260);
  const recent = 260 - ACTIVITY_PAGE_SIZE;
  const earlierStart = recent - ACTIVITY_PAGE_SIZE;
  await renderIssues("/_/issues/abc1234", issue);
  const items = () => Array.from(document.querySelectorAll('[id^="timeline-"]'), (el) => el.id);
  const revealed = () =>
    Array.from(document.querySelectorAll('[id^="timeline-"].animate-in'), (el) => el.id);
  expect(revealed()).toEqual([]);
  expect(items()).toHaveLength(4 + ACTIVITY_PAGE_SIZE);
  expect(items().slice(0, 5)).toEqual([
    "timeline-comment",
    "timeline-event-1",
    "timeline-event-2",
    "timeline-event-3",
    `timeline-event-${recent}`,
  ]);
  expect(items().at(-1)).toBe("timeline-event-259");
  expect(screen.getByText(`${recent - 4} events hidden`)).toBeDefined();
  expectFits();

  const newer = screen.getByRole("button", { name: "Load newer" });
  const older = screen.getByRole("button", { name: "Load older" });
  const showAll = screen.getByRole("button", { name: `Show all ${recent - 4} hidden events` });
  expect(older.getBoundingClientRect().top).toBe(showAll.getBoundingClientRect().top);
  expect(newer.getBoundingClientRect().top).toBe(showAll.getBoundingClientRect().top);
  issue.fail = true;
  fireEvent.click(newer);
  await screen.findByText(/Couldn’t load activity/);
  expect(items()).toHaveLength(4 + ACTIVITY_PAGE_SIZE);
  issue.fail = false;
  newer.scrollIntoView({ block: "center" });
  newer.focus();
  const top = window.scrollY;
  fireEvent.click(newer);
  await screen.findByText(`${earlierStart - 4} events hidden`);
  expect(items()[4]).toBe(`timeline-event-${earlierStart}`);
  expect(revealed()).toEqual(items().slice(4, 4 + ACTIVITY_PAGE_SIZE));
  expect(document.querySelector(".animate-highlight")).toBeNull();
  expect(window.scrollY).toBe(top);

  issue.events.push({ ...issue.events[1]!, id: "event-260" });
  issue.changes.next({ data: { entitiesChanged: [{ id: bug.id }] } });
  await waitFor(() => expect(items().at(-1)).toBe("timeline-event-260"));
  expect(revealed()).not.toContain("timeline-event-260");
  expect(items()[4]).toBe(`timeline-event-${earlierStart}`);
  expect(screen.getByText(`${earlierStart - 4} events hidden`)).toBeDefined();

  const all = screen.getByRole("button", { name: `Show all ${earlierStart - 4} hidden events` });
  all.focus();
  fireEvent.click(all);
  await waitFor(() => expect(items()).toEqual(issue.events.map((event) => `timeline-${event.id}`)));
  expect(revealed()).toEqual(items().slice(4, earlierStart));
  expect(
    screen.queryByRole("button", { name: /^(Load older|Load newer|Show .* more events?)/ }),
  ).toBeNull();
  expect(window.scrollY).toBe(top);
  expect(document.activeElement?.id).toBe("timeline-event-4");
  expect(issue.ranges).toEqual([
    { start: recent, end: 260 },
    { start: earlierStart, end: recent },
    { start: earlierStart, end: 261 },
    { start: 4, end: earlierStart },
  ]);
});

test("an overlapping opening and recent page show each event exactly once", async () => {
  const length = ACTIVITY_PAGE_SIZE + 2;
  const issue = thread(length);
  await renderIssues("/_/issues/abc1234", issue);
  expect(document.querySelectorAll('[id^="timeline-"]')).toHaveLength(length);
  expect(
    screen.queryByRole("button", { name: /^(Load older|Load newer|Show .* more events?)/ }),
  ).toBeNull();
  expect(issue.ranges).toEqual([{ start: 2, end: length }]);
});

test("a single hidden event needs only one action", async () => {
  const length = 4 + 1 + ACTIVITY_PAGE_SIZE;
  await renderIssues("/_/issues/abc1234", thread(length));
  expect(screen.queryByRole("button", { name: /Show all/ })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Show 1 more event" }));
  await waitFor(() => expect(document.querySelectorAll('[id^="timeline-"]')).toHaveLength(length));
});

test("reading from either end keeps the gap bounded across live updates", async () => {
  const size = ACTIVITY_PAGE_SIZE;
  const length = 4 + 4 * size + 1;
  const issue = thread(length);
  await renderIssues("/_/issues/abc1234", issue);

  const items = () => Array.from(document.querySelectorAll('[id^="timeline-"]'), (el) => el.id);
  const expected = (start: number, end: number) =>
    issue.events.slice(start, end).map((event) => `timeline-${event.id}`);
  const older = screen.getByRole("button", { name: "Load older" });
  older.scrollIntoView({ block: "center" });
  older.focus();
  const top = window.scrollY;
  fireEvent.click(older);
  await screen.findByText(`${2 * size + 1} events hidden`);
  expect(items()).toEqual([...expected(0, 4 + size), ...expected(length - size, length)]);
  expect(document.activeElement?.id).toBe("timeline-event-4");
  expect(window.scrollY).toBe(top);

  fireEvent.click(screen.getByRole("button", { name: "Load newer" }));
  await screen.findByText(`${size + 1} events hidden`);
  const recent = length - 2 * size;
  issue.events.push({ ...issue.events[1]!, id: "latest" });
  issue.changes.next({ data: { entitiesChanged: [{ id: bug.id }] } });
  await waitFor(() => expect(items().at(-1)).toBe("timeline-latest"));
  expect(items()).toEqual([...expected(0, 4 + size), ...expected(recent, length + 1)]);

  fireEvent.click(screen.getByRole("button", { name: "Load older" }));
  const last = await screen.findByRole("button", { name: "Show 1 more event" });
  expect(screen.queryByRole("button", { name: /^(Load older|Load newer|Show all)/ })).toBeNull();
  fireEvent.click(last);
  await waitFor(() => expect(items()).toEqual(expected(0, length + 1)));
  expect(issue.ranges).toEqual([
    { start: length - size, end: length },
    { start: 4, end: 4 + size },
    { start: recent, end: length - size },
    { start: recent, end: length + 1 },
    { start: 4 + size, end: 4 + 2 * size },
    { start: recent - 1, end: recent },
  ]);
});
