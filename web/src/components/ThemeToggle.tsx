import { Button, Tooltip } from "antd";
import { MoonOutlined, SunOutlined } from "@ant-design/icons";

import { useT } from "../i18n";
import { useThemeStore } from "../store/theme";

/**
 * Header light/dark toggle. Sits to the left of the admin-console button.
 * The choice is persisted by the theme store (localStorage) and restored
 * on the next browser session.
 */
export default function ThemeToggle() {
  const t = useT();
  const mode = useThemeStore((s) => s.theme);
  const toggleTheme = useThemeStore((s) => s.toggleTheme);
  const label = mode === "dark" ? t("shell.theme_to_light") : t("shell.theme_to_dark");

  return (
    <Tooltip title={label}>
      <Button
        type="text"
        icon={
          mode === "dark" ? (
            <SunOutlined style={{ fontSize: 20, color: "#faad14" }} />
          ) : (
            <MoonOutlined style={{ fontSize: 20, color: "#00a4dc" }} />
          )
        }
        aria-label={label}
        onClick={toggleTheme}
      />
    </Tooltip>
  );
}
