import { ApolloClient, ApolloLink, gql, InMemoryCache } from "@apollo/client";
import { Subject } from "rxjs";
import { expect, test } from "vitest";

import { sequentialQueries } from "./sequential-queries";

// Returns the requests sent, each to be answered by the test, and the functions
// sending them.
function setup() {
  const sent: Subject<ApolloLink.Result>[] = [];
  const server = new ApolloLink(() => {
    const response = new Subject<ApolloLink.Result>();
    sent.push(response);
    return response;
  });
  const link = ApolloLink.from([sequentialQueries(), server]);
  const client = new ApolloClient({ link, cache: new InMemoryCache() });
  function execute(document: string, variables = {}) {
    return ApolloLink.execute(link, { query: gql(document), variables }, { client });
  }
  return { sent, execute };
}

const nextTask = () => new Promise((resolve) => setTimeout(resolve));
const QUERY = "query Title($id: ID) { title(id: $id) }";

test("an identical query waits for the one in flight, even if it fails", async () => {
  const { sent, execute } = setup();
  const received: unknown[] = [];
  execute(QUERY).subscribe({ error: () => received.push("failed") });
  execute(QUERY).subscribe((result) => received.push(result.data));
  await nextTask();
  expect(sent).toHaveLength(1);
  sent[0]!.error(new Error("offline"));
  await nextTask();
  expect(sent).toHaveLength(2);
  sent[1]!.next({ data: { title: "new" } });
  expect(received).toEqual(["failed", { title: "new" }]);
});

test("cancelling a waiting query doesn't let the next one overtake the first", async () => {
  const { sent, execute } = setup();
  execute(QUERY).subscribe();
  execute(QUERY).subscribe().unsubscribe();
  execute(QUERY).subscribe();
  await nextTask();
  expect(sent).toHaveLength(1);
  sent[0]!.complete();
  await nextTask();
  expect(sent).toHaveLength(2);
});

test.each([
  ["queries with other variables", QUERY, { id: "1" }, { id: "2" }],
  ["identical mutations", "mutation Close { close }", {}, {}],
])("%s don't wait for each other", (_, document, first, second) => {
  const { sent, execute } = setup();
  execute(document, first).subscribe();
  execute(document, second).subscribe();
  expect(sent).toHaveLength(2);
});
