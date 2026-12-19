import { useEffect, type ReactNode } from "react";
import {
  ActivityIndicator,
  BackHandler,
  Modal,
  Pressable,
  ScrollView,
  Text,
  TextInput,
  View,
  type StyleProp,
  type TextInputProps,
  type ViewStyle,
} from "react-native";
import { useTheme } from "./theme";

export function PrimaryButton({
  label,
  onPress,
  disabled,
  busy,
  style,
}: {
  label: string;
  onPress: () => void;
  disabled?: boolean;
  busy?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const { styles } = useTheme();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled || busy}
      style={[styles.primary, (disabled || busy) && styles.disabled, style]}
    >
      {busy ? <ActivityIndicator color="#000000" /> : <Text style={styles.primaryText}>{label}</Text>}
    </Pressable>
  );
}

export function SecondaryButton({
  label,
  onPress,
  disabled,
  busy,
  style,
}: {
  label: string;
  onPress: () => void;
  disabled?: boolean;
  busy?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const { styles } = useTheme();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled || busy}
      style={[styles.secondary, (disabled || busy) && styles.disabled, style]}
    >
      {busy ? <ActivityIndicator /> : <Text style={styles.secondaryText}>{label}</Text>}
    </Pressable>
  );
}

export function Block({ children, style }: { children: ReactNode; style?: StyleProp<ViewStyle> }) {
  const { styles } = useTheme();
  return <View style={[styles.block, style]}>{children}</View>;
}

export function Field({
  label,
  ...props
}: TextInputProps & { label: string }) {
  const { styles, colors } = useTheme();
  return (
    <View style={{ gap: 8 }}>
      <Text style={styles.caption}>{label}</Text>
      <TextInput
        placeholderTextColor={colors.textGray}
        style={[styles.input, props.multiline && styles.inputMultiline]}
        {...props}
      />
    </View>
  );
}

export function Chip({
  label,
  active,
  onPress,
}: {
  label: string;
  active: boolean;
  onPress: () => void;
}) {
  const { styles } = useTheme();
  return (
    <Pressable onPress={onPress} style={[styles.chip, active && styles.chipActive]}>
      <Text style={[styles.chipText, active && styles.chipTextActive]}>{label}</Text>
    </Pressable>
  );
}

export function ErrorText({ children }: { children: ReactNode }) {
  const { styles } = useTheme();
  return <Text style={styles.error}>{children}</Text>;
}

export function Loading() {
  return (
    <View style={{ padding: 24 }}>
      <ActivityIndicator style={{ transform: [{ scale: 1.2 }] }} />
    </View>
  );
}

/** Back arrow + title used by every detail page. */
export function PageHeader({
  title,
  onBack,
  backLabel = "返回",
  right,
}: {
  title: string;
  onBack?: () => void;
  backLabel?: string;
  right?: ReactNode;
}) {
  const { styles } = useTheme();
  return (
    <View style={styles.pageHeader}>
      {onBack ? (
        <Pressable onPress={onBack} hitSlop={8}>
          <Text style={styles.pageHeaderBack}>‹ {backLabel}</Text>
        </Pressable>
      ) : null}
      <Text style={styles.pageHeaderTitle} numberOfLines={1}>
        {title}
      </Text>
      {right ?? null}
    </View>
  );
}

/** A tappable row inside a settings group. No dividers: spacing does the work. */
export function SettingRow({
  label,
  hint,
  value,
  onPress,
  right,
}: {
  label: string;
  hint?: string;
  value?: string;
  onPress?: () => void;
  right?: ReactNode;
}) {
  const { styles } = useTheme();
  let tail: ReactNode = null;
  if (right !== undefined) tail = right;
  else if (onPress) tail = <Text style={styles.chevron}>›</Text>;
  else if (value) tail = <Text style={styles.settingRowValue}>{value}</Text>;

  const body = (
    <>
      <View style={styles.settingRowBody}>
        <Text style={styles.settingRowLabel}>{label}</Text>
        {hint ? <Text style={styles.settingRowHint}>{hint}</Text> : null}
      </View>
      {tail}
    </>
  );
  if (!onPress) return <View style={styles.settingRow}>{body}</View>;
  return (
    <Pressable onPress={onPress} style={styles.settingRow}>
      {body}
    </Pressable>
  );
}

/** Bottom sheet built on the platform Modal, used for notes and fee editing. */
export function Sheet({
  visible,
  title,
  onClose,
  children,
  footer,
}: {
  visible: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
}) {
  const { styles } = useTheme();

  // Android's hardware back should close the sheet, not leave the screen.
  useEffect(() => {
    if (!visible) return;
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      onClose();
      return true;
    });
    return () => sub.remove();
  }, [visible, onClose]);

  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <View style={styles.sheetBackdrop}>
        <Pressable style={{ flex: 1 }} onPress={onClose} />
        <View style={styles.sheet}>
          <View style={styles.sheetHandle} />
          <Text style={styles.sheetTitle}>{title}</Text>
          <ScrollView
            contentContainerStyle={styles.sheetScroll}
            keyboardShouldPersistTaps="handled"
            showsVerticalScrollIndicator={false}
          >
            {children}
          </ScrollView>
          {footer}
        </View>
      </View>
    </Modal>
  );
}
