import { defineStore } from "pinia";
import type { ModelCollection, ModelItem } from "../types";
import { modelApi } from "../services/farm";

export const useModelsStore = defineStore("models", {
  state: () => ({
    initialized: false,
    loading: false,
    loadGeneration: 0,
    query: "",
    models: [] as ModelItem[],
    collections: [] as ModelCollection[],
    groups: [] as Array<{ name: string; count: number }>,
    tags: [] as Array<{ name: string; count: number }>
  }),
  actions: {
    async load(query?: string, silent = false) {
      const generation = ++this.loadGeneration;
      this.loading = !silent;
      const requestedQuery = (query ?? this.query).trim();
      try {
        const data = await modelApi.list(requestedQuery);
        if (generation !== this.loadGeneration) return;
        this.query = requestedQuery;
        this.models = data.models || [];
        this.collections = data.collections || [];
        this.groups = data.groups || [];
        this.tags = data.tags || [];
        this.initialized = true;
      } finally {
        if (generation === this.loadGeneration) this.loading = false;
      }
    }
  }
});
