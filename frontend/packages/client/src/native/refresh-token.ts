import * as SecureStore from "expo-secure-store";
import { createRefreshTokenStore } from "../lib/refreshTokenStore";

export const { getRefreshToken, setRefreshToken, clearRefreshToken } = createRefreshTokenStore({
  read: (key) => SecureStore.getItemAsync(key),
  write: (key, value) => SecureStore.setItemAsync(key, value),
  remove: (key) => SecureStore.deleteItemAsync(key),
}, "evey-refresh-token");
