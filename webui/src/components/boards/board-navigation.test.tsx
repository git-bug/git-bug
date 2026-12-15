import { ApolloClient, ApolloLink, InMemoryCache } from "@apollo/client";
import { ApolloProvider, createQueryPreloader } from "@apollo/client/react";
import { createMemoryHistory, createRouter, RouterProvider } from "@tanstack/react-router";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { EMPTY, of, Subject } from "rxjs";
import { expect, test } from "vitest";

import { typePolicies } from "@/lib/apollo";
import { rememberBoard } from "@/lib/board-preference";
import { routeTree } from "@/routeTree.gen";

function renderRepo(titles: string[], path: string) {
  const name = path.split("/")[1];
  const boards = titles.map((title, i) => ({
    __typename: "Board",
    id: `full-${i}`,
    humanId: `short-${i}`,
    title,
    description: "",
  }));
  const changes = new Subject<ApolloLink.Result>();
  let listRequests = 0;
  const client = new ApolloClient({
    cache: new InMemoryCache({ typePolicies }),
    link: new ApolloLink(({ operationName, variables }) => {
      if (variables.repo !== name) return of({ data: { repository: null } });
      if (operationName === "EntitiesChanged") {
        return variables.ids === null ? changes : EMPTY;
      }
      if (operationName === "BoardList") listRequests++;
      const repository = {
        __typename: "Repository",
        name,
        userIdentity: null,
        head: null,
        refs: { __typename: "GitRefConnection", nodes: [] },
        allBoards: { __typename: "BoardConnection", nodes: [...boards] },
        board: boards.find((board) => board.humanId === variables.prefix),
      };
      return of({ data: { repository } });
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

  return { router, boards, changes, listRequests: () => listRequests };
}

test("the board list stays live across board pages and reloads on re-entry", async () => {
  const { boards, changes, listRequests, router } = renderRepo(["Spring", "Winter"], "/_/boards");
  fireEvent.click(await screen.findByRole("link", { name: "Spring" }));
  fireEvent.click(await screen.findByRole("button", { name: "Spring Switch board" }));
  fireEvent.click(await screen.findByRole("link", { name: "Winter" }));
  await screen.findByRole("heading", { name: /Winter/ });
  const nav = within(screen.getByRole("navigation", { name: "Repository" }));
  expect(nav.getByRole("link", { current: "page" }).textContent).toBe("Boards");
  expect(listRequests()).toBe(1);

  boards.unshift({ __typename: "Board", id: "2", humanId: "2", title: "Summer", description: "" });
  changes.next({ data: { entitiesChanged: [{ id: "2" }] } });
  fireEvent.click(screen.getByRole("button", { name: "Winter Switch board" }));
  await screen.findByRole("link", { name: "Summer" });
  expect(listRequests()).toBe(2);

  fireEvent.click(screen.getByRole("link", { name: "All boards" }));
  await screen.findByRole("heading", { name: "Boards" });
  expect(listRequests()).toBe(2);
  fireEvent.click(nav.getByRole("link", { name: "Settings" }));
  await screen.findByRole("heading", { name: "Labels" });
  expect(nav.getByRole("link", { current: "page" }).textContent).toBe("Settings");
  fireEvent.click(nav.getByRole("link", { name: "Boards" }));
  await screen.findByRole("heading", { name: /Winter/ });
  expect(router.state.location.href).toBe("/_/boards/short-1");
  expect(listRequests()).toBe(3);
});

test("the Boards tab opens the only board and Back skips the list", async () => {
  const { router, listRequests } = renderRepo(["Spring"], "/_/settings/labels");
  fireEvent.click(await screen.findByRole("link", { name: "Boards" }));
  await screen.findByRole("heading", { name: "Spring" });
  expect(router.state.location.href).toBe("/_/boards/short-0");
  expect(screen.queryByRole("button", { name: /Switch board/ })).toBeNull();
  expect(listRequests()).toBe(1);

  act(() => router.history.back());
  await screen.findByRole("heading", { name: "Labels" });
});

test("on the first visit with multiple boards the tab opens the list", async () => {
  const { router } = renderRepo(["Spring", "Winter"], "/_/settings/labels");
  fireEvent.click(await screen.findByRole("link", { name: "Boards" }));
  await screen.findByRole("link", { name: "Spring" });
  expect(router.state.location.href).toBe("/_/boards");
});

test("a stale board preference opens the list instead of a missing board", async () => {
  rememberBoard("_", "removed-board");
  const { router } = renderRepo(["Spring", "Winter"], "/_/settings/labels");
  fireEvent.click(await screen.findByRole("link", { name: "Boards" }));
  await screen.findByRole("link", { name: "Spring" });
  expect(router.state.location.href).toBe("/_/boards");
});

test("a repository with no boards opens the empty list", async () => {
  const { router } = renderRepo([], "/_/settings/labels");
  fireEvent.click(await screen.findByRole("link", { name: "Boards" }));
  await screen.findByText("No boards yet.");
  expect(router.state.location.href).toBe("/_/boards");
});

test("navigation updates the page title and focuses the main content", async () => {
  renderRepo(["Spring", "Winter"], "/project/boards");
  const link = await screen.findByRole("link", { name: "Spring" });
  expect(document.title).toBe("Boards · project · git-bug");
  const main = screen.getByRole("main");
  expect(screen.getByRole("link", { name: "Skip to content" }).getAttribute("href")).toBe(
    `#${main.id}`,
  );
  link.focus();
  fireEvent.click(link);
  await screen.findByRole("heading", { name: /Spring/ });
  await waitFor(() => expect(document.activeElement).toBe(main));
  expect(document.title).toBe("Spring · Boards · project · git-bug");

  const settings = screen.getByRole("link", { name: "Settings" });
  settings.focus();
  fireEvent.click(settings);
  await screen.findByRole("heading", { name: "Labels" });
  await waitFor(() => expect(document.activeElement).toBe(main));
  expect(document.title).toBe("Labels · Settings · project · git-bug");
});
