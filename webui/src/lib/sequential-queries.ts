// Apollo link sending identical queries (same operation and variables) one after
// the other, each once the previous one completed, failed or was cancelled.
//
// Apollo normally shares one request between the identical queries in flight.
// A query that needs its own, because the one in flight may already be outdated,
// opts out with context: { queryDeduplication: false }. Sending it only after
// the older one keeps the older response from replacing the newer in the cache.

import { ApolloLink } from "@apollo/client";
import { isQueryOperation } from "@apollo/client/utilities";
import { concatMap, defer, finalize, from } from "rxjs";

export function sequentialQueries() {
  const lastDone = new Map<string, Promise<void>>();

  return new ApolloLink((operation, forward) => {
    if (!isQueryOperation(operation.query)) return forward(operation);
    const key = `${operation.operationName} ${JSON.stringify(operation.variables)}`;

    return defer(() => {
      const previous = lastDone.get(key);
      let markDone!: (value: void | Promise<void>) => void;
      const done = new Promise<void>((resolve) => {
        markDone = resolve;
      });
      lastDone.set(key, done);
      void done.then(() => {
        if (lastDone.get(key) === done) lastDone.delete(key);
      });

      const response = previous
        ? from(previous).pipe(concatMap(() => forward(operation)))
        : forward(operation);
      // if cancelled while waiting, the next one still waits for the previous
      return response.pipe(finalize(() => markDone(previous)));
    });
  });
}
