type Board = { id: string; humanId: string };

function boardPreferenceKey(repo: string) {
  return `git-bug:last-board:${repo}`;
}

export function preferredBoard(repo: string, boards: readonly Board[]) {
  if (boards.length <= 1) return boards[0];
  try {
    // A slug can be reused by another repository. Only trust a full ID
    // that still belongs to the current collection.
    const id = localStorage.getItem(boardPreferenceKey(repo));
    return boards.find((board) => board.id === id);
  } catch {
    // Without storage, show the list.
    return undefined;
  }
}

export function rememberBoard(repo: string, id: string) {
  try {
    localStorage.setItem(boardPreferenceKey(repo), id);
  } catch {
    // Navigation still works when storage is disabled or full.
  }
}
