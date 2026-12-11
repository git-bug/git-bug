import { createMemoryHistory, createRootRoute, createRouter } from "@tanstack/react-router";
import { describe, expect, it, vi } from "vitest";

const { query } = vi.hoisted(() => ({ query: vi.fn() }));

vi.mock("@/lib/apollo", () => ({ client: { query } }));

import { Route } from "@/routes/$repo/index";

describe("repository index", () => {
  async function load(repo: string, head: string | null): Promise<void> {
    query.mockResolvedValueOnce({
      data: { repository: { head: head === null ? null : { shortName: head } } },
    });
    const beforeLoad = Route.options.beforeLoad!;
    const router = createRouter({
      routeTree: createRootRoute(),
      history: createMemoryHistory({ initialEntries: [`/${repo}`] }),
    });
    function unexpectedPreload(): never {
      throw new Error("The index redirect should not preload a query");
    }
    await beforeLoad({
      context: {
        ref: repo === "_" ? null : repo,
        preloadQuery: Object.assign(unexpectedPreload, { toPromise: unexpectedPreload }),
        refsRef: null!,
      },
      params: { repo },
      abortController: new AbortController(),
      preload: false,
      location: router.latestLocation,
      navigate: router.navigate,
      buildLocation: router.buildLocation,
      cause: "enter",
      matches: [],
      routeId: "/$repo/",
      search: {},
    });
  }

  it("opens issues when the repository has no commit at HEAD", async () => {
    await expect(load("_", null)).rejects.toMatchObject({
      options: { to: "/$repo/issues", params: { repo: "_" } },
    });
  });

  it("still opens the tree for a repository with a default branch", async () => {
    await expect(load("example", "main")).rejects.toMatchObject({
      options: {
        to: "/$repo/tree/$ref/$",
        params: { repo: "example", ref: "main", _splat: "" },
      },
    });
  });
});
