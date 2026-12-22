<script setup lang="ts">
import { computed, ref } from "vue";
import { onLoad } from "@dcloudio/uni-app";
import { useAuthStore } from "../../stores/auth";
import { apiBaseUrl, runtimePlatform, saveApiBaseUrl } from "../../platform/runtime";
import { showError } from "../../services/http";

import { afterLogin, tapCode } from "../../services/tap";

const tag = ref("");
const auth = useAuthStore();
const username = ref("");
const password = ref("");
const submitting = ref(false);
const showSettings = ref(runtimePlatform() !== "h5");
const apiBase = ref(apiBaseUrl());
const platformLabel = computed(() => ({ h5: "H5", "mp-weixin": "微信小程序", app: "App", other: "跨端" })[runtimePlatform()]);

onLoad(async (query) => {
  tag.value = tapCode(query?.tag);
  try {
    if (await auth.check()) uni.reLaunch({ url: afterLogin(tag.value) });
  } catch {
    // Login remains available when the backend has not been configured yet.
  }
});

async function submit() {
  if (!username.value.trim() || !password.value) {
    uni.showToast({ title: "请输入账号和密码", icon: "none" });
    return;
  }
  saveApiBaseUrl(apiBase.value);
  submitting.value = true;
  try {
    await auth.login(username.value.trim(), password.value);
    uni.reLaunch({ url: afterLogin(tag.value) });
  } catch (error) {
    showError(error, "登录失败");
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <view class="login-page">
    <view class="login-brand">
      <image src="/static/bambu-deck-logo.png" mode="aspectFit" />
      <text class="brand-name">Bambu Deck</text>
      <text class="brand-platform">{{ platformLabel }} 移动端</text>
    </view>

    <view class="login-panel">
      <view class="panel-head">
        <text>{{ tag ? "登录后查看标签设备" : "系统登录" }}</text>
        <span>会话有效期 1 天</span>
      </view>
      <label class="form-field">
        <span>账号</span>
        <input v-model="username" placeholder="请输入系统账号" autocomplete="username" confirm-type="next" />
      </label>
      <label class="form-field">
        <span>密码</span>
        <input v-model="password" type="password" password placeholder="请输入密码" autocomplete="current-password" confirm-type="done" @confirm="submit" />
      </label>

      <button class="settings-toggle" @tap="showSettings = !showSettings">
        <wd-icon name="setting" size="30rpx" />
        <text>连接设置</text>
        <wd-icon :name="showSettings ? 'arrow-up' : 'arrow-down'" size="28rpx" />
      </button>
      <view v-if="showSettings" class="api-setting">
        <text>后端地址</text>
        <input v-model="apiBase" placeholder="例如 https://farm.example.com" />
      </view>

      <button class="login-submit" :loading="submitting" :disabled="submitting" @tap="submit">
        {{ submitting ? "正在登录" : "登录" }}
      </button>
    </view>
    <text class="login-foot">Bambu Deck Mobile · P1S</text>
  </view>
</template>

<style lang="scss" scoped>
.login-page { min-height: 100vh; padding: calc(92rpx + env(safe-area-inset-top)) 34rpx 48rpx; background: #e9eff4; }
.login-brand { display: flex; flex-direction: column; align-items: center; }.login-brand image { width: 132rpx; height: 132rpx; border-radius: 32rpx; background: #172231; box-shadow: 0 20rpx 44rpx rgba(23,34,49,.24); }.brand-name { margin-top: 24rpx; color: #111827; font-size: 45rpx; font-weight: 850; }.brand-platform { margin-top: 8rpx; padding: 8rpx 20rpx; border-radius: 999rpx; background: #d7e8f1; color: #31576d; font-size: 22rpx; }
.login-panel { max-width: 680rpx; margin: 60rpx auto 0; padding: 32rpx; border: 1px solid #bdc9d5; border-radius: 30rpx; background: #fff; box-shadow: 0 22rpx 56rpx rgba(27,50,72,.13); }.panel-head { display: flex; align-items: baseline; justify-content: space-between; margin-bottom: 30rpx; }.panel-head text { font-size: 34rpx; font-weight: 800; }.panel-head span { color: #64748b; font-size: 21rpx; }
.form-field { display: block; margin-top: 20rpx; }.form-field span,.api-setting text { display: block; margin-bottom: 10rpx; color: #45566a; font-size: 23rpx; font-weight: 650; }.form-field input,.api-setting input { height: 94rpx; padding: 0 24rpx; border: 1px solid #c2ced9; border-radius: 20rpx; background: #f5f8fa; color: #111827; font-size: 28rpx; }
.settings-toggle { width: 100%; height: 76rpx; display: flex; align-items: center; gap: 12rpx; margin-top: 22rpx; padding: 0 8rpx; background: transparent; color: #52667a; font-size: 24rpx; text-align: left; }.settings-toggle text { flex: 1; }.api-setting { margin-top: 6rpx; padding: 20rpx; border: 1px solid #d3dce5; border-radius: 20rpx; background: #eef3f7; }
.login-submit { width: 100%; height: 94rpx; margin-top: 30rpx; border-radius: 24rpx; background: #126c91; color: #fff; font-size: 30rpx; font-weight: 750; box-shadow: 0 13rpx 26rpx rgba(18,108,145,.22); }.login-submit[disabled] { opacity: .62; }
.login-foot { display: block; margin-top: 34rpx; color: #7b8998; font-size: 20rpx; text-align: center; }
</style>
