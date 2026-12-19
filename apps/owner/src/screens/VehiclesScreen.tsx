import { useCallback, useEffect, useState } from "react";
import { Alert, Pressable, ScrollView, Switch, Text, View } from "react-native";
import * as Clipboard from "expo-clipboard";
import QRCode from "react-native-qrcode-svg";
import type { components } from "@parkqr/api";
import { api, errorMessage } from "../api";
import { useTheme } from "../theme";
import { Block, ErrorText, Field, Loading, PrimaryButton, SecondaryButton } from "../ui";

type Vehicle = components["schemas"]["Vehicle"];
type Detail = components["schemas"]["VehicleDetail"];

export function VehiclesScreen({ onBack }: { onBack?: () => void }) {
  const { styles, colors } = useTheme();
  const [vehicles, setVehicles] = useState<Vehicle[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<Detail | null>(null);

  const [adding, setAdding] = useState(false);
  const [plate, setPlate] = useState("");
  const [leaveMessage, setLeaveMessage] = useState("");
  const [saving, setSaving] = useState(false);

  const [messageDraft, setMessageDraft] = useState("");
  const [phoneEnabled, setPhoneEnabled] = useState(false);
  const [phoneInput, setPhoneInput] = useState("");
  const [waitMinutes, setWaitMinutes] = useState("10");
  const [copied, setCopied] = useState("");
  const [notice, setNotice] = useState("");

  const loadList = useCallback(async () => {
    const { data, error: err } = await api.GET("/api/v1/vehicles");
    if (err || !data) {
      setError(errorMessage(err));
    } else {
      setVehicles(data.items);
      setError("");
    }
    setLoading(false);
  }, []);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  const openDetail = useCallback(async (vehicleId: string) => {
    setError("");
    const { data, error: err } = await api.GET("/api/v1/vehicles/{vehicleId}", {
      params: { path: { vehicleId } },
    });
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setSelected(data);
    setMessageDraft(data.vehicle.leave_message);
    setPhoneEnabled(data.vehicle.phone_fallback_enabled);
    setPhoneInput("");
    setWaitMinutes(String(Math.max(1, Math.round(data.vehicle.phone_fallback_wait_seconds / 60))));
    setNotice("");
    setCopied("");
  }, []);

  async function reloadDetail(vehicleId: string) {
    const { data } = await api.GET("/api/v1/vehicles/{vehicleId}", {
      params: { path: { vehicleId } },
    });
    if (data) setSelected(data);
  }

  async function createVehicle() {
    if (!plate.trim()) {
      setError("请填写车牌");
      return;
    }
    setSaving(true);
    setError("");
    const { data, error: err } = await api.POST("/api/v1/vehicles", {
      body: { plate: plate.trim(), leave_message: leaveMessage.trim() },
    });
    setSaving(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setPlate("");
    setLeaveMessage("");
    setAdding(false);
    await loadList();
    await openDetail(data.vehicle.id);
  }

  async function saveMessage() {
    if (!selected) return;
    setSaving(true);
    setError("");
    const { data, error: err } = await api.PATCH("/api/v1/vehicles/{vehicleId}", {
      params: { path: { vehicleId: selected.vehicle.id } },
      body: { leave_message: messageDraft.trim() },
    });
    setSaving(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setSelected(data);
    setNotice("留言已保存");
    await loadList();
  }

  async function toggleCall(value: boolean) {
    if (!selected) return;
    setError("");
    const { data, error: err } = await api.PATCH("/api/v1/vehicles/{vehicleId}", {
      params: { path: { vehicleId: selected.vehicle.id } },
      body: { call_enabled: value },
    });
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setSelected(data);
    setNotice(value ? "扫码呼叫已开启" : "扫码呼叫已关闭");
    await loadList();
  }

  async function savePhoneFallback() {
    if (!selected) return;
    const minutes = Number.parseInt(waitMinutes, 10);
    if (!Number.isFinite(minutes) || minutes < 1 || minutes > 1440) {
      setError("等待时间请填 1 到 1440 分钟");
      return;
    }
    setSaving(true);
    setError("");
    const body: { enabled: boolean; phone?: string; wait_seconds: number } = {
      enabled: phoneEnabled,
      wait_seconds: minutes * 60,
    };
    if (phoneInput.trim()) body.phone = phoneInput.trim();
    const { data, error: err } = await api.PUT(
      "/api/v1/vehicles/{vehicleId}/phone-fallback",
      { params: { path: { vehicleId: selected.vehicle.id } }, body },
    );
    setSaving(false);
    if (err || !data) {
      setError(errorMessage(err));
      return;
    }
    setSelected({ ...selected, vehicle: data });
    setPhoneInput("");
    setNotice(data.phone_fallback_enabled ? "电话兜底已授权" : "电话兜底已关闭");
    await loadList();
  }

  async function rotate() {
    if (!selected) return;
    setError("");
    const { error: err } = await api.POST("/api/v1/vehicles/{vehicleId}/qrcodes/rotate", {
      params: { path: { vehicleId: selected.vehicle.id } },
    });
    if (err) {
      setError(errorMessage(err));
      return;
    }
    await reloadDetail(selected.vehicle.id);
    setNotice("已生成新短码，旧二维码立即失效");
  }

  async function setCodeStatus(code: string, status: "active" | "disabled") {
    if (!selected) return;
    setError("");
    const { error: err } = await api.PATCH(
      "/api/v1/vehicles/{vehicleId}/qrcodes/{code}",
      { params: { path: { vehicleId: selected.vehicle.id, code } }, body: { status } },
    );
    if (err) {
      setError(errorMessage(err));
      return;
    }
    await reloadDetail(selected.vehicle.id);
    setNotice(status === "active" ? "短码已启用" : "短码已停用");
  }

  async function copy(value: string, label: string) {
    await Clipboard.setStringAsync(value);
    setCopied(label);
    setTimeout(() => setCopied(""), 2000);
  }

  if (loading) {
    return (
      <View style={styles.screen}>
        <Loading />
      </View>
    );
  }

  if (selected) {
    const active = selected.qrcodes.find((code) => code.status === "active");
    return (
      <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
        <View style={styles.row}>
          <Text
            style={styles.link}
            onPress={() => {
              setSelected(null);
              setNotice("");
              setError("");
            }}
          >
            ‹ 返回车辆
          </Text>
          <Text style={styles.caption}>{selected.vehicle.role === "owner" ? "车主" : "成员"}</Text>
        </View>

        <Text style={styles.h1}>{selected.vehicle.plate}</Text>

        {error ? <ErrorText>{error}</ErrorText> : null}
        {notice ? <Text style={styles.caption}>{notice}</Text> : null}

        {active ? (
          <Block>
            <View style={styles.qrWrap}>
              <QRCode value={active.url} size={200} backgroundColor="#FFFFFF" color="#000000" />
            </View>
            <Text style={styles.caption} selectable>
              {active.url}
            </Text>
            <SecondaryButton
              label={copied === "url" ? "已复制" : "复制短链"}
              onPress={() => void copy(active.url, "url")}
            />
            <Text style={styles.caption}>
              把这个二维码打印或贴在车内。短码只用于呼叫，不包含车牌以外的信息。
            </Text>
          </Block>
        ) : (
          <Block>
            <Text style={styles.body}>当前没有启用的短码。</Text>
            <SecondaryButton label="生成新短码" onPress={() => void rotate()} />
          </Block>
        )}

        <Block>
          <Text style={styles.h2}>呼叫设置</Text>
          <View style={styles.row}>
            <Text style={styles.body}>允许扫码呼叫</Text>
            <Switch
              value={selected.vehicle.call_enabled}
              onValueChange={(value) => void toggleCall(value)}
              trackColor={{ false: colors.textGray, true: colors.yellow }}
              thumbColor="#FFFFFF"
            />
          </View>
          <Field
            label="离车留言"
            value={messageDraft}
            onChangeText={setMessageDraft}
            placeholder="例如：临时停车，挡路请呼叫"
            maxLength={120}
          />
          <SecondaryButton label="保存留言" onPress={() => void saveMessage()} busy={saving} />
        </Block>

        <Block>
          <Text style={styles.h2}>电话兜底</Text>
          <Text style={styles.caption}>
            默认关闭。开启后，路人等待设定时间仍未收到回应时，才可看到预留电话。号码加密存储。
          </Text>
          <View style={styles.row}>
            <Text style={styles.body}>授权电话兜底</Text>
            <Switch
              value={phoneEnabled}
              onValueChange={setPhoneEnabled}
              trackColor={{ false: colors.textGray, true: colors.yellow }}
              thumbColor="#FFFFFF"
            />
          </View>
          {selected.vehicle.phone_masked ? (
            <Text style={styles.caption}>已保存：{selected.vehicle.phone_masked}</Text>
          ) : null}
          <Field
            label="预留电话（留空则不修改）"
            value={phoneInput}
            onChangeText={setPhoneInput}
            keyboardType="phone-pad"
            maxLength={30}
            placeholder={selected.vehicle.phone_masked || "仅用于最后兜底"}
          />
          <Field
            label="触发等待时间（分钟）"
            value={waitMinutes}
            onChangeText={setWaitMinutes}
            keyboardType="number-pad"
            maxLength={4}
          />
          <SecondaryButton
            label="保存电话兜底"
            onPress={() => void savePhoneFallback()}
            busy={saving}
          />
        </Block>

        <Block>
          <Text style={styles.h2}>二维码</Text>
          {selected.qrcodes.map((code) => (
            <View key={code.code} style={styles.row}>
              <View style={{ flex: 1, gap: 4 }}>
                <Text style={styles.mono}>{code.code}</Text>
                <Text style={styles.caption}>
                  {code.status === "active" ? "使用中" : "已停用"}
                </Text>
              </View>
              <Text
                style={styles.link}
                onPress={() =>
                  void setCodeStatus(code.code, code.status === "active" ? "disabled" : "active")
                }
              >
                {code.status === "active" ? "停用" : "启用"}
              </Text>
            </View>
          ))}
          <SecondaryButton
            label="停用旧码并生成新码"
            onPress={() =>
              Alert.alert("生成新短码？", "旧二维码会立即失效。", [
                { text: "取消", style: "cancel" },
                { text: "生成", style: "destructive", onPress: () => void rotate() },
              ])
            }
          />
        </Block>
      </ScrollView>
    );
  }

  return (
    <ScrollView contentContainerStyle={styles.scroll} keyboardShouldPersistTaps="handled">
      {onBack ? (
        <Text style={styles.link} onPress={onBack}>
          ‹ 返回设置
        </Text>
      ) : null}
      <Text style={styles.h2}>我的车辆</Text>
      {error ? <ErrorText>{error}</ErrorText> : null}

      {vehicles.length === 0 && !adding ? (
        <Block>
          <Text style={styles.body}>还没有车辆。添加一辆车后会立即生成可打印的二维码。</Text>
        </Block>
      ) : null}

      {vehicles.map((vehicle) => (
        <Pressable key={vehicle.id} onPress={() => void openDetail(vehicle.id)}>
          <Block>
            <View style={styles.row}>
              <Text style={styles.h2}>{vehicle.plate}</Text>
              <Text style={styles.caption}>{vehicle.call_enabled ? "呼叫开启" : "呼叫关闭"}</Text>
            </View>
            <Text style={vehicle.leave_message ? styles.body : styles.caption}>
              {vehicle.leave_message || "未设置离车留言"}
            </Text>
            {vehicle.phone_fallback_enabled ? (
              <Text style={styles.caption}>
                电话兜底已授权 · {vehicle.phone_masked} · 等待{" "}
                {Math.round(vehicle.phone_fallback_wait_seconds / 60)} 分钟
              </Text>
            ) : null}
          </Block>
        </Pressable>
      ))}

      {adding ? (
        <Block>
          <Text style={styles.h2}>添加车辆</Text>
          <Field
            label="车牌"
            value={plate}
            onChangeText={setPlate}
            placeholder="例如：粤B12345"
            maxLength={20}
            autoCapitalize="characters"
          />
          <Field
            label="离车留言（可选）"
            value={leaveMessage}
            onChangeText={setLeaveMessage}
            placeholder="例如：临时停车，挡路请呼叫"
            maxLength={120}
          />
          <PrimaryButton label="创建车辆" onPress={() => void createVehicle()} busy={saving} />
          <SecondaryButton label="取消" onPress={() => setAdding(false)} />
        </Block>
      ) : (
        <SecondaryButton label="添加车辆" onPress={() => setAdding(true)} />
      )}
    </ScrollView>
  );
}
