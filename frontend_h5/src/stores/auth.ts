import { defineStore } from "pinia";
import { authApi } from "../services/farm";

export const useAuthStore = defineStore("auth", {
  state: () => ({
    checking: true,
    authenticated: false,
    username: "",
    expiresAt: null as number | null
  }),
  actions: {
    async check() {
      this.checking = true;
      try {
        const data = await authApi.session();
        this.authenticated = Boolean(data.authenticated);
        this.username = data.user?.username || "";
        this.expiresAt = data.expires_at || null;
      } finally {
        this.checking = false;
      }
      return this.authenticated;
    },
    async login(username: string, password: string) {
      await authApi.login(username, password);
      await this.check();
    },
    async logout() {
      await authApi.logout();
      this.authenticated = false;
      this.username = "";
      this.expiresAt = null;
    }
  }
});
