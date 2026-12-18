<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue';
import { ArrowLeft, ArrowRight, RefreshLeft, VideoPause, VideoPlay } from '@element-plus/icons-vue';
import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { legend, travel, type Paths } from '../toolpathTypes';

const props = defineProps<{ version: number; path: string }>();
const host = ref<HTMLDivElement>();
const error = ref('');
const paths = shallowRef<Paths>();
const layer = ref(1), single = ref(false), showTravel = ref(false), playing = ref(false);
const current = computed(() => paths.value?.layers[layer.value-1]);
const total = computed(() => paths.value?.layers.length ?? 0);
const used = computed(() => new Set(paths.value?.kinds));
let worker: Worker | undefined, renderer: THREE.WebGLRenderer | undefined;
let controls: OrbitControls | undefined, observer: ResizeObserver | undefined, timer: number | undefined;
const scene = new THREE.Scene();
const camera = new THREE.OrthographicCamera(-1,1,1,-1,0.01,10000);
const bounds = new THREE.Box3(), center = new THREE.Vector3();
const lines: {geometry:THREE.BufferGeometry; material:THREE.LineBasicMaterial; offsets:number[]}[] = [];
function stop() {
  window.clearInterval(timer);
  playing.value = false;
}
function play() {
  if (playing.value) return stop();
  if (layer.value === total.value) layer.value = 1;
  playing.value = true;
  timer = window.setInterval(() => {
    if (layer.value < total.value) layer.value++;
    if (layer.value === total.value) stop();
  }, 140);
}
function draw() { renderer?.render(scene, camera); }
function fit(top = false) {
  if (!controls) return;
  camera.zoom = 1;
  camera.position.copy(center).add(top ? new THREE.Vector3(0,-0.001,1000) : new THREE.Vector3(560,-770,750));
  controls.target.copy(center);
  controls.update();
  resize();
}
function resize() {
  if (!host.value || !renderer) return;
  const {clientWidth:w,clientHeight:h} = host.value;
  if (!w || !h) return;
  const span = Math.max(1,bounds.getSize(new THREE.Vector3()).length()) * 0.54;
  camera.right = span * Math.max(1,w/h); camera.left = -camera.right;
  camera.top = span * Math.max(1,h/w); camera.bottom = -camera.top;
  camera.updateProjectionMatrix();
  renderer.setSize(w,h,false);
  draw();
}
function updateLayer() {
  lines.forEach(({geometry, offsets, material},i) => {
    const from = single.value ? offsets[layer.value-1] : 0;
    geometry.setDrawRange(from,offsets[layer.value]-from);
    material.visible = i === 0 || showTravel.value;
  });
  draw();
}
watch([layer,single,showTravel], updateLayer);
function setup(data: Paths) {
  // Two index buffers share the same coordinates. Scrubbing only changes draw ranges.
  const pos = new THREE.BufferAttribute(data.positions,3);
  const palette = legend.map(([,color])=>new THREE.Color(color));
  const colors = new Uint8Array(data.kinds.length*6);
  const point = new THREE.Vector3();
  let flight = 0;
  data.kinds.forEach((kind,i) => {
    if (kind === travel) { flight++; return; }
    const c = palette[kind];
    for (let j=i*6;j<i*6+6;j+=3) {
      bounds.expandByPoint(point.fromArray(data.positions,j));
      colors[j]=Math.round(c.r*255); colors[j+1]=Math.round(c.g*255); colors[j+2]=Math.round(c.b*255);
    }
  });
  bounds.getCenter(center);
  for (const moving of [false,true]) {
    const indices = new Uint32Array(2*(moving ? flight : data.kinds.length-flight));
    let n = 0;
    const offsets = [0];
    for (const l of data.layers) {
      for(let i=l.start;i<l.end;i++) {
        if ((data.kinds[i] === travel) !== moving) continue;
        indices[n++] = i*2; indices[n++] = i*2+1;
      }
      offsets.push(n);
    }
    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute('position',pos);
    if (!moving) geometry.setAttribute('color',new THREE.BufferAttribute(colors,3,true));
    geometry.setIndex(new THREE.BufferAttribute(indices,1));
    const material = new THREE.LineBasicMaterial(moving ? {color:legend[travel][1],transparent:true,opacity:0.7} : {vertexColors:true});
    lines.push({geometry, material, offsets});
    scene.add(new THREE.LineSegments(geometry,material));
  }
  scene.background = new THREE.Color(0xf4f8fa);
  renderer = new THREE.WebGLRenderer({antialias:true,preserveDrawingBuffer:true});
  renderer.setPixelRatio(Math.min(2,devicePixelRatio));
  host.value!.append(renderer.domElement);
  camera.up.set(0,0,1);
  controls = new OrbitControls(camera,renderer.domElement);
  controls.minZoom = 0.2; controls.maxZoom = 120;
  controls.addEventListener('change',draw);
  paths.value = data;
  layer.value = data.layers.length;
  fit(); updateLayer();
  observer = new ResizeObserver(resize);
  observer.observe(host.value!);
}
onMounted(()=>{
  worker = new Worker(new URL('../toolpath.worker.ts',import.meta.url),{type:'module'});
  worker.onmessage = ({data}) => {
    worker?.terminate();
    if (data.error) { error.value = data.error; return; }
    try { setup(data.paths); } catch { error.value = '无法绘制路径，请检查浏览器 WebGL 支持'; }
  };
  worker.onerror = () => { error.value = '路径解析失败，请重新打开预览'; worker?.terminate(); };
  worker.postMessage({version:props.version,path:props.path});
});
onBeforeUnmount(()=>{
  stop(); worker?.terminate(); observer?.disconnect(); controls?.dispose();
  for (const {geometry,material} of lines) {geometry.dispose();material.dispose();}
  renderer?.dispose(); renderer?.forceContextLoss();
});
</script>
<template>
  <div class="toolpath">
    <div ref="host" class="path-canvas">
      <div v-if="error || !paths" class="notice" role="status">{{error || '正在解析当前盘路径…'}}</div>
      <div v-else class="views">
        <el-button size="small" @click="fit(true)">俯视</el-button>
        <el-button size="small" :icon="RefreshLeft" title="重置视角" aria-label="重置视角" @click="fit()" />
      </div>
    </div>
    <div v-if="current && !error" class="path-controls">
      <div class="legend">
        <template v-for="([label,color],id) in legend" :key="id">
          <span v-if="used.has(id) && (id!==travel || showTravel)"><i :style="{background:color}"/>{{label}}</span>
        </template>
      </div>
      <div class="options">
        <strong>{{paths?.inferred?'估算层':'第'}} {{ layer }} / {{ total }} 层</strong>
        <span>Z {{ Number(current.z.toFixed(3)) }} mm</span>
        <el-checkbox v-model="single" size="small">仅当前层</el-checkbox>
        <el-checkbox v-if="used.has(travel)" v-model="showTravel" size="small">空驶</el-checkbox>
      </div>
      <div class="track">
        <el-button circle :disabled="total<2" :icon="playing?VideoPause:VideoPlay" :title="playing?'暂停':'逐层播放'" :aria-label="playing?'暂停':'逐层播放'" @click="play"/>
        <el-button circle :icon="ArrowLeft" :disabled="layer<=1" aria-label="上一层" title="上一层" @click="stop();layer--"/>
        <el-slider v-model="layer" :min="1" :max="Math.max(2,total)" :disabled="total<2" aria-label="层号" @pointerdown="stop" @keydown="stop"/>
        <el-button circle :icon="ArrowRight" :disabled="layer>=total" aria-label="下一层" title="下一层" @click="stop();layer++"/>
      </div>
    </div>
  </div>
</template>
<style scoped>
.toolpath{position:absolute;inset:0;display:flex;flex-direction:column;color:#243f4f;font-size:12px}
.path-canvas{position:relative;flex:1;min-height:0;overflow:hidden}
.path-canvas :deep(canvas){display:block;width:100%;height:100%}
.notice{position:absolute;inset:0;display:grid;place-items:center;padding:20px}
.views{position:absolute;right:10px;top:10px;display:flex;gap:5px}
.path-controls{background:white;padding:10px 14px;border:1px solid #dee8eb;border-radius:0 0 6px 6px}
.legend,.options,.track,.legend span{display:flex;align-items:center;gap:10px}
.legend,.options{flex-wrap:wrap;row-gap:2px}
.legend span{gap:5px;color:#456170}
.legend i{width:10px;height:10px;border-radius:2px}
.options{margin:7px 0;font-variant-numeric:tabular-nums}
.options strong{font-size:14px}
.options span{margin-right:auto}
.options .el-checkbox,.toolpath .el-button{margin:0}
.track .el-slider{flex:1;min-width:0;margin:0 10px;--el-slider-main-bg-color:#008568}
</style>
