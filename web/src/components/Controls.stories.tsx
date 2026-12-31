import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";
import { Button, Input } from "./Controls";
import { Dialog } from "./Dialog";
import { Menu } from "./Menu";
import { Status } from "./Status";
import theme from "./theme.module.css";
import { useState } from "react";

export default {
  title: "Shared/Controls",
  parameters: { layout: "fullscreen" },
} satisfies Meta;

const row = { display: "flex", gap: 12, flexWrap: "wrap", alignItems: "center" } as const;

function Samples({ mode }: { mode: "light" | "dark" }) {
  const [level, setLevel] = useState("Medium");
  return (
    <section className={theme.theme} data-theme={mode} aria-label={mode}
      style={{ display: "grid", padding: 24, gap: 20, paddingBottom: 100 }}>
      <strong>{mode === "dark" ? "Dark" : "Light"}</strong>
      <div style={row}>
        <Button primary>Normal</Button>
        <Button primary data-preview="hover">Hover</Button>
        <Button primary data-preview="focus">Focus</Button>
        <Button primary data-preview="pressed">Pressed</Button>
        <Button primary disabled>Disabled</Button>
        <Button primary loading>Loading</Button>
      </div>
      <div style={row}>
        <Input label="Name" placeholder="Untitled" />
        <Input label="Error" error="Name required" />
      </div>
      <div style={row}>
        <Status status="pending" />
        <Status status="running" />
        <Status status="success" />
        <Status status="failed" />
        <Status status="waiting" reason="Approval" />
        <Status status="cancelled" />
        <Status status="skipped" />
      </div>
      <div style={row}>
        <Menu label={level} items={[
          { label: "Medium", action: () => setLevel("Medium") },
          { label: "High", action: () => setLevel("High") },
        ]} />
        <Dialog label="Open dialog" title="Review">
          <Input label="Comment" />
        </Dialog>
      </div>
    </section>
  );
}

export const BothThemes: StoryObj = {
  render: () => <><Samples mode="dark" /><Samples mode="light" /></>,
  async play({ canvasElement }) {
    const regions = within(canvasElement).getAllByRole("region");
    await expect(regions.map(region => getComputedStyle(region).backgroundColor))
      .toEqual(["rgb(16, 17, 19)", "rgb(255, 255, 255)"]);
    const layouts = regions.map(region => {
      const view = within(region);
      const button = (name: string) => view.getByRole("button", { name });
      const backgrounds = ["Normal", "Hover", "Pressed"].map(name =>
        getComputedStyle(button(name)).backgroundColor);
      expect(new Set(backgrounds).size).toBe(3);
      expect(getComputedStyle(button("Focus")).outlineStyle).toBe("solid");
      expect(button("Disabled")).toBeDisabled();
      expect(button("Loading")).toBeDisabled();
      expect(button("Loading")).toHaveAttribute("aria-busy", "true");
      expect(view.getByRole("textbox", { name: "Error" })).toHaveAccessibleDescription("Name required");
      expect(view.getByRole("alert")).toBeVisible();
      return Array.from(region.querySelectorAll("button, input, [data-status]"))
        .filter(element => element.getClientRects().length > 0)
        .map(element => {
          const rect = element.getBoundingClientRect();
          return [rect.x, rect.y - region.getBoundingClientRect().y, rect.width, rect.height];
        });
    });
    await expect(layouts[0]).toEqual(layouts[1]);
    const view = within(canvasElement);
    const trigger = view.getAllByText("Open dialog")[0];
    await userEvent.click(trigger);
    await expect(view.getByRole("dialog")).toBeVisible();
    await userEvent.click(view.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(view.queryByRole("dialog")).toBeNull());
    await expect(trigger).toHaveFocus();
  },
};
