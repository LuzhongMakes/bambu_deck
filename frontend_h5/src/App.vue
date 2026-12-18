<script setup lang="ts">
import { onLaunch } from "@dcloudio/uni-app";

onLaunch(() => {
  // Platform initialization stays in stores and adapters so every target shares the same lifecycle.
});
</script>

<style lang="scss">
@import "./styles/tokens.scss";

page {
  min-height: 100%;
  background: var(--farm-page);
  color: var(--farm-ink);
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
}

view,
text,
button,
input,
textarea {
  box-sizing: border-box;
}

button::after {
  border: 0;
}
</style>
