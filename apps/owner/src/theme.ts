import { useMemo } from "react";
import { StyleSheet, useColorScheme } from "react-native";
import { palette, type ColorScheme } from "@parkqr/tokens";

export function useTheme() {
  const dark = useColorScheme() === "dark";
  const colors = palette(dark);
  const styles = useMemo(() => makeStyles(colors), [colors]);
  return { colors, styles, dark };
}

export function makeStyles(c: ColorScheme) {
  return StyleSheet.create({
    safe: {
      flex: 1,
      backgroundColor: c.white,
    },
    screen: {
      flex: 1,
      backgroundColor: c.white,
    },
    scroll: {
      paddingHorizontal: 24,
      paddingBottom: 32,
      gap: 24,
    },
    header: {
      flexDirection: "row",
      alignItems: "baseline",
      gap: 8,
      paddingHorizontal: 24,
      paddingTop: 8,
      paddingBottom: 8,
    },
    brand: {
      fontSize: 15,
      fontWeight: "800",
      color: c.black,
    },
    brandSub: {
      fontSize: 13,
      color: c.textGray,
    },
    h1: {
      fontSize: 56,
      lineHeight: 60,
      fontWeight: "800",
      letterSpacing: -1,
      color: c.black,
    },
    h2: {
      fontSize: 24,
      fontWeight: "700",
      color: c.black,
    },
    timer: {
      fontSize: 56,
      lineHeight: 60,
      fontWeight: "800",
      color: c.black,
      fontVariant: ["tabular-nums"],
    },
    body: {
      fontSize: 15,
      lineHeight: 22,
      color: c.black,
    },
    caption: {
      fontSize: 13,
      lineHeight: 19,
      color: c.textGray,
    },
    block: {
      backgroundColor: c.fog,
      borderRadius: 16,
      padding: 24,
      gap: 12,
    },
    row: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "space-between",
      gap: 16,
    },
    input: {
      backgroundColor: c.white,
      borderRadius: 16,
      paddingHorizontal: 16,
      paddingVertical: 14,
      fontSize: 15,
      color: c.black,
    },
    inputMultiline: {
      minHeight: 88,
      textAlignVertical: "top",
    },
    primary: {
      minHeight: 64,
      borderRadius: 16,
      backgroundColor: c.yellow,
      alignItems: "center",
      justifyContent: "center",
      paddingHorizontal: 24,
    },
    primaryText: {
      fontSize: 24,
      fontWeight: "700",
      color: "#000000",
    },
    secondary: {
      minHeight: 56,
      borderRadius: 16,
      backgroundColor: c.fog,
      alignItems: "center",
      justifyContent: "center",
      paddingHorizontal: 24,
    },
    secondaryText: {
      fontSize: 15,
      color: c.black,
    },
    disabled: {
      opacity: 0.45,
    },
    chip: {
      paddingHorizontal: 16,
      paddingVertical: 10,
      borderRadius: 999,
      backgroundColor: c.fog,
    },
    chipActive: {
      backgroundColor: c.black,
    },
    chipText: {
      fontSize: 15,
      color: c.black,
    },
    chipTextActive: {
      color: c.white,
    },
    chips: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 8,
    },
    tabbar: {
      flexDirection: "row",
      backgroundColor: c.fog,
      paddingHorizontal: 8,
      paddingTop: 8,
    },
    tab: {
      flex: 1,
      alignItems: "center",
      paddingVertical: 12,
      gap: 4,
    },
    tabText: {
      fontSize: 13,
      color: c.textGray,
    },
    tabTextActive: {
      fontSize: 13,
      color: c.black,
      fontWeight: "700",
    },
    badge: {
      minWidth: 18,
      height: 18,
      paddingHorizontal: 5,
      borderRadius: 999,
      backgroundColor: c.yellow,
      alignItems: "center",
      justifyContent: "center",
    },
    badgeText: {
      fontSize: 11,
      color: "#000000",
      fontWeight: "700",
    },
    error: {
      fontSize: 13,
      lineHeight: 19,
      color: c.black,
      fontWeight: "600",
    },
    mono: {
      fontFamily: "monospace",
      fontSize: 15,
      color: c.black,
    },
    qrWrap: {
      alignItems: "center",
      backgroundColor: "#FFFFFF",
      borderRadius: 16,
      padding: 16,
      alignSelf: "center",
    },
    dividerless: {
      height: 8,
    },
    link: {
      fontSize: 15,
      color: c.black,
      textDecorationLine: "underline",
    },
    pageHeader: {
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      paddingVertical: 8,
    },
    pageHeaderBack: {
      fontSize: 15,
      color: c.textGray,
      paddingVertical: 8,
      paddingRight: 8,
    },
    pageHeaderTitle: {
      flex: 1,
      fontSize: 24,
      fontWeight: "700",
      color: c.black,
    },
    hero: {
      backgroundColor: c.black,
      borderRadius: 24,
      padding: 24,
      gap: 12,
    },
    heroLabel: {
      fontSize: 13,
      color: c.white,
      opacity: 0.7,
    },
    heroPlate: {
      fontSize: 24,
      fontWeight: "700",
      color: c.white,
    },
    heroTimer: {
      fontSize: 56,
      lineHeight: 60,
      fontWeight: "800",
      color: c.white,
      fontVariant: ["tabular-nums"],
    },
    heroCaption: {
      fontSize: 13,
      lineHeight: 19,
      color: c.white,
      opacity: 0.7,
    },
    heroBadge: {
      alignSelf: "flex-start",
      backgroundColor: c.yellow,
      borderRadius: 999,
      paddingHorizontal: 12,
      paddingVertical: 6,
    },
    heroBadgeText: {
      fontSize: 13,
      fontWeight: "700",
      color: "#000000",
    },
    statusRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 8,
    },
    statusPill: {
      backgroundColor: c.fog,
      borderRadius: 999,
      paddingHorizontal: 16,
      paddingVertical: 10,
    },
    statusPillText: {
      fontSize: 13,
      color: c.black,
    },
    money: {
      fontSize: 24,
      fontWeight: "800",
      color: c.black,
      fontVariant: ["tabular-nums"],
    },
    settingRow: {
      minHeight: 56,
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "space-between",
      gap: 16,
    },
    settingRowBody: {
      flex: 1,
      gap: 4,
    },
    settingRowLabel: {
      fontSize: 15,
      color: c.black,
    },
    settingRowHint: {
      fontSize: 13,
      lineHeight: 19,
      color: c.textGray,
    },
    settingRowValue: {
      fontSize: 15,
      color: c.textGray,
    },
    chevron: {
      fontSize: 24,
      color: c.textGray,
    },
    sheetBackdrop: {
      flex: 1,
      backgroundColor: "rgba(0,0,0,0.35)",
      justifyContent: "flex-end",
    },
    sheet: {
      backgroundColor: c.white,
      borderTopLeftRadius: 24,
      borderTopRightRadius: 24,
      padding: 24,
      paddingBottom: 32,
      gap: 16,
      maxHeight: "88%",
    },
    sheetHandle: {
      width: 40,
      height: 4,
      borderRadius: 999,
      backgroundColor: c.fog,
      alignSelf: "center",
    },
    sheetTitle: {
      fontSize: 24,
      fontWeight: "700",
      color: c.black,
    },
    sheetScroll: {
      gap: 16,
    },
    tabCapsule: {
      paddingHorizontal: 20,
      paddingVertical: 8,
      borderRadius: 999,
      // Always keep an opaque background: on Android a view that starts
      // transparent and later becomes opaque drops its rounded corners
      // (react-native#52415). fog matches the tab bar, so it stays invisible.
      backgroundColor: c.fog,
    },
    tabCapsuleActive: {
      backgroundColor: c.black,
    },
    tabLabel: {
      fontSize: 13,
      color: c.textGray,
    },
    tabLabelActive: {
      fontSize: 13,
      color: c.white,
      fontWeight: "700",
    },
    listRow: {
      backgroundColor: c.fog,
      borderRadius: 16,
      padding: 16,
      gap: 8,
    },
    tinyBadge: {
      alignSelf: "flex-start",
      backgroundColor: c.fog,
      borderRadius: 999,
      paddingHorizontal: 10,
      paddingVertical: 4,
    },
    tinyBadgeText: {
      fontSize: 13,
      color: c.black,
    },
    heroSmall: {
      fontSize: 24,
      fontWeight: "800",
      color: c.black,
      fontVariant: ["tabular-nums"],
    },
  });
}
