// Sticky navigation bar. Two states: root page (logo only) and repo page
// (logo + Code/Issues/Boards/Settings nav + New issue button + avatar).
import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { withApollo, withRepoRouter, withRouter } from "@/../.storybook/decorators";

import { Header } from "./header";

const meta = {
  component: Header,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof Header>;

export default meta;
type Story = StoryObj<typeof meta>;

// At "/" — no repo in URL, only logo and theme picker shown.
export const RootPage: Story = {
  decorators: [withRouter, withApollo],
};

// Inside a repo — shows Code + Issues + Boards + Settings nav links, New issue button, and avatar.
export const RepoPage: Story = {
  decorators: [withRepoRouter, withApollo],
};

export const ThemePicker: Story = {
  decorators: [withRepoRouter, withApollo],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole("link", { name: "View profile of Mock User" })).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Change theme" }));
    const page = within(canvasElement.ownerDocument.body);
    const dialog = await page.findByRole("dialog", { name: "Change theme" });
    const theme = within(dialog).getByRole("radio", { name: "Light" });
    await expect(theme).toBeChecked();
    await waitFor(() => expect(theme).toHaveFocus());
  },
};
