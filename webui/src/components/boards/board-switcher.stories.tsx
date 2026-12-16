import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { withRouter } from "@/../.storybook/decorators";
import { makeFragmentData } from "@/__generated__/fragment-masking";

import { BOARD_SWITCHER_BOARDS_FRAGMENT, BoardSwitcher } from "./board-switcher";

function makeBoards(boards: { id: string; humanId: string; title: string }[]) {
  return makeFragmentData(
    {
      __typename: "BoardConnection" as const,
      nodes: boards.map((board) => ({ __typename: "Board" as const, ...board })),
    },
    BOARD_SWITCHER_BOARDS_FRAGMENT,
  );
}

const severalBoards = makeBoards([
  { id: "a1b2c3d4", humanId: "a1b2c3d", title: "Release 0.13" },
  { id: "e5f6a7b8", humanId: "e5f6a7b", title: "Webui" },
  { id: "c9d0e1f2", humanId: "c9d0e1f", title: "Triage" },
]);

const meta = {
  component: BoardSwitcher,
  decorators: [withRouter],
  args: { repo: "_", boards: severalBoards, current: { id: "e5f6a7b8", title: "Webui" } },
} satisfies Meta<typeof BoardSwitcher>;

export default meta;
type Story = StoryObj<typeof meta>;

export const SeveralBoards: Story = {};

export const OnlyBoard: Story = {
  args: {
    boards: makeBoards([{ id: "e5f6a7b8", humanId: "e5f6a7b", title: "Webui" }]),
  },
};

// Opened: every board links to its page, the one shown is marked, and the last
// link goes to the list of boards.
export const Opened: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const trigger = canvas.getByRole("button", { name: "Webui Switch board" });
    await userEvent.click(within(trigger).getByText("Webui"));
    const page = within(canvasElement.ownerDocument.body);
    await waitFor(() => expect(page.getByRole("link", { name: "Triage" })).toBeVisible());

    await expect(page.getByRole("link", { name: "Release 0.13" })).toHaveAttribute(
      "href",
      "/_/boards/a1b2c3d",
    );
    await expect(page.getByRole("link", { name: "Webui" })).toHaveAttribute("aria-current", "page");
    await expect(page.getByRole("link", { name: "Triage" })).not.toHaveAttribute("aria-current");
    await expect(page.getByRole("link", { name: "All boards" })).toHaveAttribute(
      "href",
      "/_/boards",
    );
  },
};
