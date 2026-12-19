/**
 * ParkQR design tokens.
 *
 * 黑、白、雾灰、文字灰、主色黄；字号 56 / 24 / 15 / 13；
 * 间距为 8 的倍数；色块圆角 16，页面容器 24。
 * 不提供阴影、渐变、分割线令牌。
 */
export const colors = {
  black: '#000000',
  white: '#FFFFFF',
  fog: '#F2F2F2',
  textGray: '#666666',
  yellow: '#FFC400',
} as const;

export const darkColors = {
  black: '#FFFFFF',
  white: '#000000',
  fog: '#1A1A1A',
  textGray: '#A6A6A6',
  yellow: '#FFC400',
} as const;

export const fontSizes = {
  display: 56,
  title: 24,
  body: 15,
  caption: 13,
} as const;

export const spacing = {
  xs: 8,
  sm: 16,
  md: 24,
  lg: 32,
  xl: 40,
  xxl: 48,
} as const;

export const radius = {
  block: 16,
  page: 24,
  pill: 999,
} as const;

export type ColorScheme = {
  black: string;
  white: string;
  fog: string;
  textGray: string;
  yellow: string;
};

export function palette(dark: boolean): ColorScheme {
  return dark ? darkColors : colors;
}
