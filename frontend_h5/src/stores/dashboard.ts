import { defineStore } from "pinia";
import type { CloudAccount, EventItem, Printer } from "../types";
import { dashboardApi } from "../services/farm";

const GROUP_KEY = "bambu_deck_mobile_group";
const GROUP_SAVED_KEY = "bambu_deck_mobile_group_saved_at";
const GROUP_TTL = 24 * 60 * 60 * 1000;
const SNAPSHOT_REFRESH_INTERVAL = 12 * 1000;
let dashboardLoad: Promise<void> | null = null;

function savedGroup() {
  const savedAt = Number(uni.getStorageSync(GROUP_SAVED_KEY) || 0);
  if (!savedAt || Date.now() - savedAt > GROUP_TTL) {
    uni.removeStorageSync(GROUP_KEY);
    uni.removeStorageSync(GROUP_SAVED_KEY);
    return "__all__";
  }
  return String(uni.getStorageSync(GROUP_KEY) || "__all__");
}

export const useDashboardStore = defineStore("dashboard", {
  state: () => ({
    initialized: false,
    loading: false,
    refreshing: false,
    selectedGroup: savedGroup(),
    groups: [] as Array<{ name: string; count: number }>,
    printers: [] as Printer[],
    cloudAccounts: [] as CloudAccount[],
    cloudUsername: "",
    events: [] as EventItem[],
    snapshotRevision: {} as Record<string, number>,
    snapshotTouchedAt: {} as Record<string, number>,
    lastLoadedAt: 0,
    lastLoadedGroup: ""
  }),
  getters: {
    onlineCount: (state) => state.printers.filter((item) => item.online).length,
    printingCount: (state) => state.printers.filter((item) => item.online && item.job?.active).length,
    errorCount: (state) => state.printers.filter((item) => item.hms?.active || item.job?.status?.state === "error").length
  },
  actions: {
    setGroup(group: string) {
      this.selectedGroup = group || "__all__";
      uni.setStorageSync(GROUP_KEY, this.selectedGroup);
      uni.setStorageSync(GROUP_SAVED_KEY, Date.now());
    },
    async load(silent = false) {
      const requestedGroup = this.selectedGroup;
      if (dashboardLoad) {
        await dashboardLoad;
        if (this.selectedGroup === requestedGroup && this.lastLoadedGroup !== requestedGroup) await this.load(silent);
        return;
      }
      this.loading = !silent;
      dashboardLoad = (async () => {
        const data = await dashboardApi.load(requestedGroup);
        if (this.selectedGroup !== requestedGroup) return;
        this.groups = data.groups || [];
        this.cloudAccounts = data.cloud_accounts || [];
        this.cloudUsername = data.session?.display_name || data.session?.username || "";
        this.events = data.events || [];
        const current = new Map(this.printers.map((item) => [item.serial, item]));
        this.printers = (data.printers || []).map((item) => ({ ...current.get(item.serial), ...item }));
        this.touchSnapshotRevisions();
        this.initialized = true;
        this.lastLoadedAt = Date.now();
        this.lastLoadedGroup = requestedGroup;
      })();
      try {
        await dashboardLoad;
      } finally {
        dashboardLoad = null;
        this.loading = false;
      }
      if (this.selectedGroup !== requestedGroup) await this.load(true);
    },
    async requestRefresh() {
      if (this.refreshing) return;
      this.refreshing = true;
      try {
        await dashboardApi.refresh(this.selectedGroup, true);
        setTimeout(() => this.load(true), 1800);
      } finally {
        this.refreshing = false;
      }
    },
    async refreshPrinter(serial: string, delay = 0) {
      if (delay) await new Promise((resolve) => setTimeout(resolve, delay));
      await dashboardApi.refreshPrinter(serial);
      await this.load(true);
      this.touchSnapshotRevisions([serial], true);
    },
    updatePrinter(serial: string, changes: Partial<Printer>) {
      const index = this.printers.findIndex((item) => item.serial === serial);
      if (index >= 0) this.printers[index] = { ...this.printers[index], ...changes };
    },
    touchSnapshotRevisions(serials?: string[], force = false) {
      const now = Date.now();
      const targets = new Set(serials || []);
      for (const printer of this.printers) {
        if (targets.size && !targets.has(printer.serial)) continue;
        if (!printer.online || (!printer.snapshot_enabled && printer.connection?.source !== "cloud")) continue;
        const last = this.snapshotTouchedAt[printer.serial] || 0;
        if (force || !last || now - last >= SNAPSHOT_REFRESH_INTERVAL) {
          this.snapshotTouchedAt[printer.serial] = now;
          this.snapshotRevision[printer.serial] = now;
        }
      }
    }
  }
});
