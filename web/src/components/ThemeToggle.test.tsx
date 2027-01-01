import { beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import ThemeToggle from "./ThemeToggle";
import { useThemeStore } from "../store/theme";

const KEY = "knox-media-theme";

describe("ThemeToggle", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute("data-theme");
    useThemeStore.setState({ theme: "dark" });
  });

  it("shows the light-mode action label while dark and toggles on click", () => {
    render(<ThemeToggle />);
    // Default locale zh-CN resolves shell.theme_to_light.
    const btn = screen.getByRole("button", { name: "切换到浅色模式" });
    expect(btn).toBeInTheDocument();

    fireEvent.click(btn);
    expect(useThemeStore.getState().theme).toBe("light");
    expect(localStorage.getItem(KEY)).toBe("light");
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("shows the dark-mode action label after switching to light", () => {
    useThemeStore.getState().setTheme("light");
    render(<ThemeToggle />);
    expect(screen.getByRole("button", { name: "切换到深色模式" })).toBeInTheDocument();
  });
});
