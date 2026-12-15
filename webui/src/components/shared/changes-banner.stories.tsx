import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, within } from "storybook/test";

import { ChangesBanner } from "./changes-banner";

const meta = {
  component: ChangesBanner,
  args: { onRefresh: fn() },
} satisfies Meta<typeof ChangesBanner>;

export default meta;
type Story = StoryObj<typeof meta>;

export const OneChange: Story = {
  args: { count: 1 },
};

export const SeveralChanges: Story = {
  args: { count: 3 },
  play: async ({ args, canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole("button", { name: "Refresh" }));
    await expect(args.onRefresh).toHaveBeenCalledOnce();
  },
};

export const NoChange: Story = {
  args: { count: 0 },
  play: async ({ canvasElement }) => {
    await expect(within(canvasElement).queryByRole("status")).toBeNull();
  },
};

// after the live updates reconnected
export const UnknownChanges: Story = {
  args: { count: null },
};

// a refresh counts the changes anew from its start
export const Refreshing: Story = {
  args: { count: 0, refreshing: true },
  play: async ({ canvasElement }) => {
    await expect(within(canvasElement).getByRole("button", { name: "Refresh" })).toBeDisabled();
  },
};

export const Failed: Story = {
  args: { count: 0, failed: true },
  play: async ({ args, canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole("button", { name: "Retry" }));
    await expect(args.onRefresh).toHaveBeenCalledOnce();
  },
};
