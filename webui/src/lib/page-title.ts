import { useParams } from "@tanstack/react-router";
import { useLayoutEffect } from "react";

// The main landmark is labelled by the document title. Update it before
// the shell moves focus, including when a live query changes a page's name.
export function usePageTitle(title: string) {
  const { repo } = useParams({ strict: false });
  useLayoutEffect(() => {
    document.title = [title, repo === "_" ? null : repo, "git-bug"].filter(Boolean).join(" · ");
  }, [title, repo]);
}
