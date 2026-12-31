// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { Button } from "./Controls";
import { Menu } from "./Menu";
import { Status } from "./Status";

afterEach(cleanup);

it("navigates, wraps, dismisses and activates menu items from the keyboard", async () => {
  const user = userEvent.setup();
  const select = vi.fn();
  render(<>
    <Button>Previous</Button>
    <Menu label="Level" items={[
      { label: "Low", action: vi.fn() },
      { label: "High", action: select },
    ]} />
    <Button>Next</Button>
  </>);
  const trigger = screen.getByText("Level");
  await user.tab();
  await user.tab();
  await user.keyboard("{ArrowUp}");
  expect(document.activeElement).toBe(screen.getByText("High"));
  await user.keyboard("{ArrowDown}");
  expect(document.activeElement).toBe(screen.getByText("Low"));
  await user.keyboard("{Escape}");
  expect(document.activeElement).toBe(trigger);
  expect(screen.queryByRole("menu")).toBeNull();
  expect(select).not.toHaveBeenCalled();
  await user.keyboard("{Enter}{End}{Enter}");
  expect(select).toHaveBeenCalledOnce();
  expect(document.activeElement).toBe(trigger);
  await user.keyboard("{ArrowDown}{Tab}");
  expect(document.activeElement).toBe(screen.getByText("Next"));
  await user.tab({ shift: true });
  await user.keyboard("{ArrowDown}");
  await user.tab({ shift: true });
  expect(document.activeElement).toBe(screen.getByText("Previous"));
  expect(screen.queryByRole("menu")).toBeNull();
});

it("shows a distinct icon and text for each execution state", () => {
  const states = ["pending", "running", "success", "failed", "cancelled", "skipped"] as const;
  render(<>
    {states.map(status => <Status key={status} status={status} />)}
    <Status status="waiting" reason="Human input" />
  </>);
  const icons = [...states, "waiting"].map(status => {
    const label = screen.getByText(new RegExp("^" + status, "i"));
    const icon = label.querySelector("svg");
    expect(icon?.getAttribute("aria-hidden")).toBe("true");
    return icon?.innerHTML;
  });
  expect(new Set(icons).size).toBe(7);
  screen.getByText("Waiting · Human input");
});
