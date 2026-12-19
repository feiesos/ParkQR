import { palette, spacing } from "@parkqr/tokens";

/**
 * Push design tokens into CSS custom properties so plain CSS can use them.
 * This is the only place the visitor app reads token values directly.
 *
 * Inline custom properties win over stylesheet rules, so the light/dark swap
 * has to happen here rather than in a prefers-color-scheme media query.
 */
export function applyTheme() {
  const query = window.matchMedia("(prefers-color-scheme: dark)");
  const apply = () => {
    const colors = palette(query.matches);
    const root = document.documentElement;
    const vars: Record<string, string> = {
      "--c-black": colors.black,
      "--c-white": colors.white,
      "--c-fog": colors.fog,
      "--c-text-gray": colors.textGray,
      "--c-yellow": colors.yellow,
      "--space-xs": `${spacing.xs}px`,
      "--space-sm": `${spacing.sm}px`,
      "--space-md": `${spacing.md}px`,
      "--space-lg": `${spacing.lg}px`,
      "--space-xl": `${spacing.xl}px`,
    };
    for (const [key, value] of Object.entries(vars)) {
      root.style.setProperty(key, value);
    }
  };

  apply();
  query.addEventListener("change", apply);
}
