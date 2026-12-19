import AsyncStorage from "@react-native-async-storage/async-storage";

const TOKEN_KEY = "parkqr.token";
const RECOVERY_KEY = "parkqr.recovery_code";

export const storage = {
  async getToken(): Promise<string | null> {
    return AsyncStorage.getItem(TOKEN_KEY);
  },
  async setToken(token: string): Promise<void> {
    await AsyncStorage.setItem(TOKEN_KEY, token);
  },
  async clearToken(): Promise<void> {
    await AsyncStorage.removeItem(TOKEN_KEY);
  },
  async getRecovery(): Promise<string | null> {
    return AsyncStorage.getItem(RECOVERY_KEY);
  },
  async setRecovery(code: string): Promise<void> {
    await AsyncStorage.setItem(RECOVERY_KEY, code);
  },
};
