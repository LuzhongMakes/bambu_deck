<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { Aim, Rank, RefreshLeft, RefreshRight, ScaleToOriginal } from "@element-plus/icons-vue";
import * as THREE from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import { TransformControls, type TransformControlsMode } from "three/examples/jsm/controls/TransformControls.js";
import { STLLoader } from "three/examples/jsm/loaders/STLLoader.js";
import { OBJLoader } from "three/examples/jsm/loaders/OBJLoader.js";
import { ThreeMFLoader } from "three/examples/jsm/loaders/3MFLoader.js";

type SlicerManifest = Record<string, any>;
type SlicerInstanceRecord = {
  id: string;
  source_id?: string;
  plate_id?: string;
  source_build_index?: number | null;
  transform?: Record<string, any>;
  visible?: boolean;
};
type SourceTemplate = {
  format: "stl" | "obj" | "3mf" | "unknown";
  object: THREE.Object3D;
};
type SlicerTransform = {
  position: [number, number, number];
  rotation: [number, number, number];
  scale: [number, number, number];
};
type SlicerInstanceBounds = {
  width: number;
  depth: number;
  height: number;
  minX: number;
  maxX: number;
  minY: number;
  maxY: number;
  minZ: number;
  maxZ: number;
};
type AutoOrientResult = {
  ready: boolean;
  oriented: number;
  skipped: number;
};

const props = defineProps<{
  manifest: SlicerManifest | null;
  plateId: string;
  selectedInstanceId?: string;
  invalidInstanceIds?: string[];
}>();

const emit = defineEmits<{
  (event: "select-instance", instanceId: string): void;
  (event: "instance-contextmenu", payload: { instanceId: string; clientX: number; clientY: number }): void;
  (event: "transform-change", payload: { instanceId: string; transform: SlicerTransform }): void;
  (event: "bounds-change", payload: Record<string, SlicerInstanceBounds>): void;
}>();

const canvasRef = ref<HTMLCanvasElement | null>(null);
const wrapRef = ref<HTMLElement | null>(null);
const loading = ref(false);
const errorText = ref("");
const transformMode = ref<TransformControlsMode>("translate");

let renderer: THREE.WebGLRenderer | null = null;
let scene: THREE.Scene | null = null;
let camera: THREE.PerspectiveCamera | null = null;
let controls: OrbitControls | null = null;
let transformControls: TransformControls | null = null;
let transformHelper: THREE.Object3D | null = null;
let transformDragging = false;
let animationFrame = 0;
let resizeObserver: ResizeObserver | null = null;
let loadGeneration = 0;
const plateRoot = new THREE.Group();
const modelRoot = new THREE.Group();
const sceneObjects = new Map<string, THREE.Object3D>();
const sourceCache = new Map<string, Promise<SourceTemplate>>();

const instances = computed(() => {
  const manifest = props.manifest || {};
  const all = manifest.instances && typeof manifest.instances === "object" ? manifest.instances : {};
  return Object.entries(all)
    .map(([id, value]) => ({ ...(value as SlicerInstanceRecord), id }))
    .filter((item) => String(item.plate_id || "") === props.plateId && item.visible !== false);
});

const plateDimensions = computed(() => {
  const manifest = props.manifest || {};
  const plate = Array.isArray(manifest.plates)
    ? manifest.plates.find((item: Record<string, any>) => String(item.id || "") === props.plateId)
    : null;
  const volume = manifest.build_volume && typeof manifest.build_volume === "object" ? manifest.build_volume : {};
  return {
    width: boundedDimension(plate?.width ?? volume.width, 256),
    depth: boundedDimension(plate?.depth ?? volume.depth, 256)
  };
});

type PlatePoint = [number, number];

function plateAreaPoints(value: unknown): PlatePoint[] {
  if (!Array.isArray(value)) return [];
  return value.map((item) => {
    if (Array.isArray(item) && item.length >= 2) {
      const x = Number(item[0]);
      const y = Number(item[1]);
      return Number.isFinite(x) && Number.isFinite(y) ? [x, y] as PlatePoint : null;
    }
    const parts = String(item || "").toLowerCase().split("x", 2).map(Number);
    return parts.length === 2 && parts.every(Number.isFinite) ? [parts[0], parts[1]] as PlatePoint : null;
  }).filter((item): item is PlatePoint => Boolean(item));
}

const printableRegion = computed(() => {
  const volume = props.manifest?.build_volume && typeof props.manifest.build_volume === "object" ? props.manifest.build_volume : {};
  const width = plateDimensions.value.width;
  const depth = plateDimensions.value.depth;
  const center = Array.isArray(volume.center) ? volume.center : [];
  const centerX = Number.isFinite(Number(center[0])) ? Number(center[0]) : width / 2;
  const centerY = Number.isFinite(Number(center[1])) ? Number(center[1]) : depth / 2;
  const sourceOuter = plateAreaPoints(volume.printable_area);
  return {
    outer: (sourceOuter.length >= 3 ? sourceOuter : [[0, 0], [width, 0], [width, depth], [0, depth]] as PlatePoint[])
      .map(([x, y]) => [x - centerX, y - centerY] as PlatePoint),
    exclude: plateAreaPoints(volume.bed_exclude_area).map(([x, y]) => [x - centerX, y - centerY] as PlatePoint)
  };
});

const sourceLoadKey = computed(() => {
  const sources = Array.isArray(props.manifest?.sources) ? props.manifest?.sources : [];
  const sourceKeys = sources.map((item: Record<string, any>) => [item.id, item.db_id, item.filename]);
  const instanceKeys = instances.value.map((item) => [item.id, item.source_id, item.source_build_index]);
  return JSON.stringify([props.plateId, sourceKeys, instanceKeys]);
});

function boundedDimension(value: unknown, fallback: number) {
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed >= 50 && parsed <= 1000 ? parsed : fallback;
}

function initScene() {
  const canvas = canvasRef.value;
  const wrap = wrapRef.value;
  if (!canvas || !wrap || renderer) return;
  renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
  renderer.outputColorSpace = THREE.SRGBColorSpace;
  scene = new THREE.Scene();
  camera = new THREE.PerspectiveCamera(45, 1, 0.1, 5000);
  controls = new OrbitControls(camera, canvas);
  controls.enableDamping = true;
  controls.target.set(0, 0, 0);
  transformControls = new TransformControls(camera, canvas);
  transformControls.size = 0.82;
  transformControls.translationSnap = 0.1;
  transformControls.rotationSnap = deg(1);
  transformControls.scaleSnap = 0.01;
  transformControls.setMode(transformMode.value);
  transformHelper = transformControls.getHelper();
  transformControls.addEventListener("dragging-changed", (event) => {
    transformDragging = Boolean(event.value);
    if (controls) controls.enabled = !transformDragging;
  });
  transformControls.addEventListener("objectChange", handleTransformObjectChange);

  scene.add(new THREE.HemisphereLight(0xffffff, 0x8492a6, 2.1));
  const key = new THREE.DirectionalLight(0xffffff, 2.5);
  key.position.set(180, 260, 160);
  scene.add(key);
  scene.add(plateRoot);
  scene.add(modelRoot);
  scene.add(transformHelper);
  rebuildPlate();
  resetCamera();
  resizeObserver = new ResizeObserver(resizeRenderer);
  resizeObserver.observe(wrap);
  resizeRenderer();
  animate();
}

function rebuildPlate() {
  disposeChildren(plateRoot);
  const { width, depth } = plateDimensions.value;
  const plate = new THREE.Mesh(
    new THREE.BoxGeometry(width, 4, depth),
    new THREE.MeshStandardMaterial({ color: 0xf8fafc, roughness: 0.82, metalness: 0.06 })
  );
  plate.position.y = -2;
  plateRoot.add(plate);

  const gridSize = Math.max(width, depth);
  const grid = new THREE.GridHelper(gridSize, 16, 0x8291a5, 0xcbd5e1);
  grid.scale.set(width / gridSize, 1, depth / gridSize);
  grid.position.y = 0.35;
  plateRoot.add(grid);

  const edge = new THREE.LineSegments(
    new THREE.EdgesGeometry(new THREE.BoxGeometry(width, 1, depth)),
    new THREE.LineBasicMaterial({ color: 0x94a3b8, transparent: true, opacity: 0.72 })
  );
  edge.position.y = 0.8;
  plateRoot.add(edge);

  const printableSurface = polygonSurface(printableRegion.value.outer, 0x0f766e, 0.1);
  if (printableSurface) {
    printableSurface.position.y = 0.55;
    plateRoot.add(printableSurface);
  }
  const printableEdge = polygonOutline(printableRegion.value.outer, 0x0891b2);
  if (printableEdge) {
    printableEdge.position.y = 1.05;
    plateRoot.add(printableEdge);
  }
  const excludedSurface = polygonSurface(printableRegion.value.exclude, 0xdc2626, 0.28);
  if (excludedSurface) {
    excludedSurface.position.y = 0.9;
    plateRoot.add(excludedSurface);
  }
  const excludedEdge = polygonOutline(printableRegion.value.exclude, 0xdc2626);
  if (excludedEdge) {
    excludedEdge.position.y = 1.15;
    plateRoot.add(excludedEdge);
  }
  updateTransformLimits();
}

function polygonSurface(points: PlatePoint[], color: number, opacity: number) {
  if (points.length < 3) return null;
  const shape = new THREE.Shape();
  shape.moveTo(points[0][0], points[0][1]);
  points.slice(1).forEach(([x, y]) => shape.lineTo(x, y));
  shape.closePath();
  const mesh = new THREE.Mesh(
    new THREE.ShapeGeometry(shape),
    new THREE.MeshBasicMaterial({ color, transparent: true, opacity, side: THREE.DoubleSide, depthWrite: false })
  );
  mesh.rotation.x = -Math.PI / 2;
  return mesh;
}

function polygonOutline(points: PlatePoint[], color: number) {
  if (points.length < 3) return null;
  const geometry = new THREE.BufferGeometry().setFromPoints(points.map(([x, y]) => new THREE.Vector3(x, 0, -y)));
  return new THREE.LineLoop(geometry, new THREE.LineBasicMaterial({ color, linewidth: 2 }));
}

function updateTransformLimits() {
  if (!transformControls) return;
  const boundedControls = transformControls as TransformControls & { minX: number };
  boundedControls.minX = -plateDimensions.value.width / 2;
  transformControls.maxX = plateDimensions.value.width / 2;
  transformControls.minY = 0;
  transformControls.maxY = Math.max(plateDimensions.value.width, plateDimensions.value.depth, 256);
  transformControls.minZ = -plateDimensions.value.depth / 2;
  transformControls.maxZ = plateDimensions.value.depth / 2;
}

function resetCamera() {
  if (!camera || !controls) return;
  const size = Math.max(plateDimensions.value.width, plateDimensions.value.depth, 180);
  camera.position.set(size * 0.82, size * 0.72, size * 0.82);
  controls.target.set(0, 0, 0);
  controls.update();
}

function resizeRenderer() {
  if (!renderer || !camera || !wrapRef.value) return;
  const width = Math.min(2400, Math.max(320, wrapRef.value.clientWidth || 320));
  const height = Math.min(900, Math.max(320, wrapRef.value.clientHeight || 680));
  renderer.setSize(width, height, false);
  camera.aspect = width / height;
  camera.updateProjectionMatrix();
}

function animate() {
  if (!renderer || !scene || !camera) return;
  controls?.update();
  renderer.render(scene, camera);
  animationFrame = window.requestAnimationFrame(animate);
}

function clearModels() {
  transformControls?.detach();
  sceneObjects.clear();
  disposeChildren(modelRoot);
  emit("bounds-change", {});
}

function disposeChildren(root: THREE.Object3D) {
  while (root.children.length) {
    const child = root.children.pop();
    if (child) disposeObject(child);
  }
}

function disposeObject(object: THREE.Object3D) {
  object.traverse((child) => {
    const mesh = child as THREE.Mesh;
    if (mesh.geometry) mesh.geometry.dispose();
    const material = mesh.material;
    if (Array.isArray(material)) material.forEach((item) => item.dispose());
    else if (material) material.dispose();
  });
}

function disposeSourceCache() {
  for (const pending of sourceCache.values()) {
    pending.then((item) => disposeObject(item.object)).catch(() => undefined);
  }
  sourceCache.clear();
}

async function reloadModels() {
  initScene();
  const generation = ++loadGeneration;
  errorText.value = "";
  if (!props.manifest || !instances.value.length) {
    clearModels();
    loading.value = false;
    return;
  }
  loading.value = true;
  try {
    const loaded = await Promise.all(instances.value.map((item) => loadInstanceObject(item)));
    if (generation !== loadGeneration) {
      loaded.forEach(disposeObject);
      return;
    }
    clearModels();
    loaded.forEach((object, index) => {
      const item = instances.value[index];
      if (!item) {
        disposeObject(object);
        return;
      }
      object.name = item.id;
      object.userData.instanceId = item.id;
      object.traverse((child) => {
        child.userData.instanceId = item.id;
      });
      sceneObjects.set(item.id, object);
      modelRoot.add(object);
    });
    syncSceneState();
    syncTransformAttachment();
    fitCamera();
  } catch (error) {
    errorText.value = error instanceof Error ? error.message : "模型预览加载失败";
  } finally {
    if (generation === loadGeneration) loading.value = false;
  }
}

async function loadInstanceObject(instance: SlicerInstanceRecord) {
  const source = sourceForInstance(instance);
  if (!source) return placeholderObject(instance.id);
  try {
    const template = await loadSourceTemplate(source);
    let sourceObject: THREE.Object3D;
    if (template.format === "3mf" && hasBuildIndex(instance) && template.object.children[Number(instance.source_build_index)]) {
      const buildItem = template.object.children[Number(instance.source_build_index)];
      sourceObject = hasRenderableMesh(buildItem) ? cloneRenderable(buildItem) : cloneRenderable(template.object);
      sourceObject.position.set(0, 0, 0);
      sourceObject.updateMatrix();
    } else {
      sourceObject = cloneRenderable(template.object);
    }
    if (!hasRenderableMesh(sourceObject)) throw new Error("模型文件没有可渲染网格");
    paintObject(sourceObject, instance.id);
    const normalized = orientAndNormalize(sourceObject);
    const wrapper = new THREE.Group();
    wrapper.add(normalized);
    return wrapper;
  } catch {
    return placeholderObject(instance.id);
  }
}

function hasBuildIndex(instance: SlicerInstanceRecord) {
  return instance.source_build_index !== null
    && instance.source_build_index !== undefined
    && Number.isInteger(Number(instance.source_build_index))
    && Number(instance.source_build_index) >= 0;
}

function sourceForInstance(instance: SlicerInstanceRecord) {
  const sources = Array.isArray(props.manifest?.sources) ? props.manifest?.sources : [];
  return sources.find((source: Record<string, any>) => String(source.id) === String(instance.source_id));
}

function loadSourceTemplate(source: Record<string, any>) {
  const key = `${Number(source.db_id || 0)}:${String(source.filename || "")}`;
  const cached = sourceCache.get(key);
  if (cached) return cached;
  const pending = fetchSourceTemplate(source).catch((error) => {
    sourceCache.delete(key);
    throw error;
  });
  sourceCache.set(key, pending);
  return pending;
}

async function fetchSourceTemplate(source: Record<string, any>): Promise<SourceTemplate> {
  const sourceId = Number(source.db_id || 0);
  if (!sourceId) throw new Error("模型源文件标识无效");
  const response = await fetch(`/api/slicer/sources/${sourceId}/download`, { credentials: "same-origin" });
  if (!response.ok) throw new Error(`模型源文件读取失败 HTTP ${response.status}`);
  const buffer = await response.arrayBuffer();
  const filename = String(source.filename || "").toLowerCase();
  if (filename.endsWith(".stl")) {
    const geometry = new STLLoader().parse(buffer);
    geometry.computeVertexNormals();
    return { format: "stl", object: new THREE.Mesh(geometry, modelMaterial(false)) };
  }
  if (filename.endsWith(".obj")) {
    return { format: "obj", object: new OBJLoader().parse(new TextDecoder().decode(buffer)) };
  }
  if (filename.endsWith(".3mf") || filename.endsWith(".gcode.3mf")) {
    return { format: "3mf", object: new ThreeMFLoader().parse(buffer) };
  }
  throw new Error("暂不支持该模型预览格式");
}

function cloneRenderable(source: THREE.Object3D) {
  const clone = source.clone(true);
  clone.traverse((child) => {
    const mesh = child as THREE.Mesh;
    if (mesh.geometry) mesh.geometry = mesh.geometry.clone();
    if (Array.isArray(mesh.material)) mesh.material = mesh.material.map((item) => item.clone());
    else if (mesh.material) mesh.material = mesh.material.clone();
  });
  return clone;
}

function hasRenderableMesh(object: THREE.Object3D) {
  let found = false;
  object.traverse((child) => {
    if (found) return;
    const mesh = child as THREE.Mesh;
    const position = mesh.geometry?.getAttribute?.("position");
    if (mesh.isMesh && position && position.count > 0) found = true;
  });
  return found;
}

function orientAndNormalize(source: THREE.Object3D) {
  const axisRoot = new THREE.Group();
  axisRoot.rotation.x = -Math.PI / 2;
  axisRoot.add(source);
  axisRoot.updateMatrixWorld(true);
  const box = new THREE.Box3().setFromObject(axisRoot);
  if (!box.isEmpty()) {
    const center = new THREE.Vector3();
    box.getCenter(center);
    axisRoot.position.x -= center.x;
    axisRoot.position.z -= center.z;
    axisRoot.position.y -= box.min.y;
  }
  return axisRoot;
}

function modelMaterial(selected: boolean, invalid = false) {
  return new THREE.MeshStandardMaterial({
    color: invalid ? 0xdc2626 : selected ? 0xf6c343 : 0x3988d7,
    emissive: invalid ? 0x450a0a : selected ? 0x3a2a00 : 0x000000,
    emissiveIntensity: invalid || selected ? 0.16 : 0,
    roughness: 0.56,
    metalness: 0.1
  });
}

function paintObject(object: THREE.Object3D, instanceId: string) {
  object.traverse((child) => {
    const mesh = child as THREE.Mesh;
    if (!mesh.isMesh) return;
    const previous = mesh.material;
    if (Array.isArray(previous)) previous.forEach((item) => item.dispose());
    else if (previous) previous.dispose();
    mesh.material = modelMaterial(instanceId === props.selectedInstanceId, props.invalidInstanceIds?.includes(instanceId));
  });
}

function placeholderObject(instanceId: string) {
  const wrapper = new THREE.Group();
  const mesh = new THREE.Mesh(new THREE.BoxGeometry(36, 24, 36), modelMaterial(instanceId === props.selectedInstanceId, props.invalidInstanceIds?.includes(instanceId)));
  mesh.position.y = 12;
  wrapper.add(mesh);
  return wrapper;
}

function syncSceneState() {
  const manifestInstances = props.manifest?.instances && typeof props.manifest.instances === "object"
    ? props.manifest.instances
    : {};
  for (const [instanceId, object] of sceneObjects) {
    const instance = manifestInstances[instanceId] || {};
    if (!transformDragging || instanceId !== props.selectedInstanceId) {
      applyTransform(object, instance.transform || {});
    }
    setObjectSelected(object, instanceId === props.selectedInstanceId, Boolean(props.invalidInstanceIds?.includes(instanceId)));
  }
  syncTransformAttachment();
  publishBounds();
}

function publishBounds() {
  const payload: Record<string, SlicerInstanceBounds> = {};
  for (const [instanceId, object] of sceneObjects) {
    object.updateMatrixWorld(true);
    const box = new THREE.Box3().setFromObject(object);
    if (box.isEmpty()) continue;
    const size = new THREE.Vector3();
    box.getSize(size);
    payload[instanceId] = {
      width: rounded(size.x),
      depth: rounded(size.z),
      height: rounded(size.y),
      minX: rounded(box.min.x),
      maxX: rounded(box.max.x),
      minY: rounded(-box.max.z),
      maxY: rounded(-box.min.z),
      minZ: rounded(box.min.y),
      maxZ: rounded(box.max.y)
    };
  }
  emit("bounds-change", payload);
}

function syncTransformAttachment() {
  if (!transformControls) return;
  const selected = props.selectedInstanceId ? sceneObjects.get(props.selectedInstanceId) : null;
  if (!selected) {
    transformControls.detach();
    return;
  }
  if (transformControls.object !== selected) transformControls.attach(selected);
}

function applyTransform(object: THREE.Object3D, transform: Record<string, any>) {
  const position = vectorValues(transform.position, [0, 0, 0]);
  const rotation = vectorValues(transform.rotation, [0, 0, 0]);
  const scale = vectorValues(transform.scale, [1, 1, 1]);
  object.position.set(position[0], position[2], -position[1]);

  const slicerRotation = new THREE.Quaternion().setFromEuler(
    new THREE.Euler(deg(rotation[0]), deg(rotation[1]), deg(rotation[2]), "XYZ")
  );
  const basis = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), -Math.PI / 2);
  object.quaternion.copy(basis).multiply(slicerRotation).multiply(basis.clone().invert());
  object.scale.set(scale[0], scale[2], scale[1]);
  object.updateMatrixWorld(true);
}

function vectorValues(value: unknown, fallback: [number, number, number]): [number, number, number] {
  if (!Array.isArray(value)) return [...fallback];
  return [0, 1, 2].map((index) => {
    const parsed = Number(value[index]);
    return Number.isFinite(parsed) ? parsed : fallback[index];
  }) as [number, number, number];
}

function deg(value: number) {
  return (Number(value || 0) * Math.PI) / 180;
}

function radToDeg(value: number) {
  return (Number(value || 0) * 180) / Math.PI;
}

function rounded(value: number, digits = 3) {
  const factor = 10 ** digits;
  const result = Math.round(Number(value || 0) * factor) / factor;
  return Object.is(result, -0) ? 0 : result;
}

function transformFromObject(object: THREE.Object3D): SlicerTransform {
  const basis = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), -Math.PI / 2);
  const slicerQuaternion = basis.clone().invert().multiply(object.quaternion).multiply(basis);
  const slicerEuler = new THREE.Euler().setFromQuaternion(slicerQuaternion, "XYZ");
  return {
    position: [rounded(object.position.x), rounded(-object.position.z), rounded(object.position.y)],
    rotation: [rounded(radToDeg(slicerEuler.x)), rounded(radToDeg(slicerEuler.y)), rounded(radToDeg(slicerEuler.z))],
    scale: [rounded(object.scale.x), rounded(object.scale.z), rounded(object.scale.y)]
  };
}

function handleTransformObjectChange() {
  const instanceId = String(props.selectedInstanceId || "");
  const object = instanceId ? sceneObjects.get(instanceId) : null;
  if (!instanceId || !object) return;
  emit("transform-change", { instanceId, transform: transformFromObject(object) });
  publishBounds();
}

function setTransformMode(mode: TransformControlsMode) {
  transformMode.value = mode;
  if (!transformControls) return;
  transformControls.setMode(mode);
  transformControls.space = mode === "translate" ? "world" : "local";
}

function resetSelectedTransform() {
  const instanceId = String(props.selectedInstanceId || "");
  if (!instanceId) return;
  emit("transform-change", {
    instanceId,
    transform: { position: [0, 0, 0], rotation: [0, 0, 0], scale: [1, 1, 1] }
  });
}

function autoOrientPlate(): AutoOrientResult {
  if (loading.value || !sceneObjects.size) {
    return { ready: false, oriented: 0, skipped: sceneObjects.size };
  }
  const manifestInstances = props.manifest?.instances && typeof props.manifest.instances === "object"
    ? props.manifest.instances
    : {};
  const candidates: Array<[number, number, number]> = [
    [0, 0, 0],
    [90, 0, 0],
    [-90, 0, 0],
    [0, 90, 0],
    [0, -90, 0],
    [0, 0, 90],
    [0, 0, -90]
  ];
  let oriented = 0;
  let skipped = 0;
  for (const [instanceId, object] of sceneObjects) {
    const instance = manifestInstances[instanceId] || {};
    const current = instance.transform || {};
    const position = vectorValues(current.position, [0, 0, 0]);
    const scale = vectorValues(current.scale, [1, 1, 1]);
    let best: { rotation: [number, number, number]; height: number; baseArea: number } | null = null;
    for (const rotation of candidates) {
      applyTransform(object, { position: [position[0], position[1], 0], rotation, scale });
      const box = new THREE.Box3().setFromObject(object);
      if (box.isEmpty()) continue;
      const size = new THREE.Vector3();
      box.getSize(size);
      if (size.x > plateDimensions.value.width + 0.2 || size.z > plateDimensions.value.depth + 0.2) continue;
      const height = size.y;
      const baseArea = size.x * size.z;
      if (!best || height < best.height - 0.05 || (Math.abs(height - best.height) <= 0.05 && baseArea > best.baseArea)) {
        best = { rotation, height, baseArea };
      }
    }
    if (!best) {
      applyTransform(object, current);
      skipped += 1;
      continue;
    }
    applyTransform(object, { position: [position[0], position[1], 0], rotation: best.rotation, scale });
    const settledBox = new THREE.Box3().setFromObject(object);
    if (!settledBox.isEmpty()) {
      const halfWidth = plateDimensions.value.width / 2;
      const halfDepth = plateDimensions.value.depth / 2;
      if (settledBox.min.x < -halfWidth) object.position.x += -halfWidth - settledBox.min.x;
      if (settledBox.max.x > halfWidth) object.position.x -= settledBox.max.x - halfWidth;
      if (settledBox.min.z < -halfDepth) object.position.z += -halfDepth - settledBox.min.z;
      if (settledBox.max.z > halfDepth) object.position.z -= settledBox.max.z - halfDepth;
      object.position.y -= settledBox.min.y;
      object.updateMatrixWorld(true);
    }
    emit("transform-change", { instanceId, transform: transformFromObject(object) });
    oriented += 1;
  }
  publishBounds();
  return { ready: true, oriented, skipped };
}

function setObjectSelected(object: THREE.Object3D, selected: boolean, invalid: boolean) {
  object.traverse((child) => {
    const mesh = child as THREE.Mesh;
    const materials = Array.isArray(mesh.material) ? mesh.material : mesh.material ? [mesh.material] : [];
    materials.forEach((material) => {
      if (!(material instanceof THREE.MeshStandardMaterial)) return;
      material.color.setHex(invalid ? 0xdc2626 : selected ? 0xf6c343 : 0x3988d7);
      material.emissive.setHex(invalid ? 0x450a0a : selected ? 0x3a2a00 : 0x000000);
      material.emissiveIntensity = invalid || selected ? 0.16 : 0;
    });
  });
}

function captureThumbnail(): string {
  if (!scene || loading.value || !sceneObjects.size) return "";
  const captureCanvas = document.createElement("canvas");
  const captureRenderer = new THREE.WebGLRenderer({
    canvas: captureCanvas,
    antialias: true,
    alpha: false,
    preserveDrawingBuffer: true
  });
  const helperWasVisible = transformHelper?.visible ?? false;
  try {
    plateRoot.updateMatrixWorld(true);
    modelRoot.updateMatrixWorld(true);
    const bounds = new THREE.Box3().setFromObject(plateRoot);
    bounds.union(new THREE.Box3().setFromObject(modelRoot));
    if (bounds.isEmpty()) return "";
    const center = new THREE.Vector3();
    const size = new THREE.Vector3();
    bounds.getCenter(center);
    bounds.getSize(size);
    const radius = Math.max(size.x, size.y, size.z, 180);
    const captureCamera = new THREE.PerspectiveCamera(38, 1, 0.1, 5000);
    captureCamera.position.set(
      center.x + radius * 1.45,
      center.y + radius * 1.2,
      center.z + radius * 1.45
    );
    captureCamera.lookAt(center);
    captureCamera.updateProjectionMatrix();
    captureRenderer.setPixelRatio(1);
    captureRenderer.setSize(512, 512, false);
    captureRenderer.outputColorSpace = THREE.SRGBColorSpace;
    captureRenderer.setClearColor(0xf4f7fa, 1);
    if (transformHelper) transformHelper.visible = false;
    captureRenderer.render(scene, captureCamera);
    return captureCanvas.toDataURL("image/png");
  } catch {
    return "";
  } finally {
    if (transformHelper) transformHelper.visible = helperWasVisible;
    captureRenderer.dispose();
    captureRenderer.forceContextLoss();
  }
}

defineExpose({ autoOrientPlate, captureThumbnail });

function fitCamera() {
  if (!camera || !controls) return;
  const box = new THREE.Box3().setFromObject(modelRoot);
  if (box.isEmpty()) {
    resetCamera();
    return;
  }
  const center = new THREE.Vector3();
  const size = new THREE.Vector3();
  box.getCenter(center);
  box.getSize(size);
  const radius = Math.max(size.x, size.y, size.z, plateDimensions.value.width * 0.6, plateDimensions.value.depth * 0.6);
  camera.position.set(center.x + radius * 1.25, center.y + radius * 1.05, center.z + radius * 1.25);
  controls.target.copy(center);
  controls.update();
}

function instanceAtPoint(clientX: number, clientY: number) {
  if (!camera || !canvasRef.value) return;
  const rect = canvasRef.value.getBoundingClientRect();
  const pointer = new THREE.Vector2(
    ((clientX - rect.left) / rect.width) * 2 - 1,
    -((clientY - rect.top) / rect.height) * 2 + 1
  );
  const raycaster = new THREE.Raycaster();
  raycaster.setFromCamera(pointer, camera);
  const hit = raycaster.intersectObjects(modelRoot.children, true).find((item) => item.object.userData.instanceId);
  return hit?.object.userData.instanceId ? String(hit.object.userData.instanceId) : "";
}

function handlePointerDown(event: PointerEvent) {
  const instanceId = instanceAtPoint(event.clientX, event.clientY);
  if (instanceId) emit("select-instance", instanceId);
}

function handleContextMenu(event: MouseEvent) {
  const instanceId = instanceAtPoint(event.clientX, event.clientY);
  if (!instanceId) return;
  event.preventDefault();
  emit("select-instance", instanceId);
  emit("instance-contextmenu", { instanceId, clientX: event.clientX, clientY: event.clientY });
}

onMounted(async () => {
  await nextTick();
  initScene();
  await reloadModels();
});

onBeforeUnmount(() => {
  loadGeneration += 1;
  if (animationFrame) window.cancelAnimationFrame(animationFrame);
  resizeObserver?.disconnect();
  controls?.dispose();
  transformControls?.removeEventListener("objectChange", handleTransformObjectChange);
  transformControls?.detach();
  transformControls?.dispose();
  if (transformHelper && scene) scene.remove(transformHelper);
  transformControls = null;
  transformHelper = null;
  clearModels();
  disposeChildren(plateRoot);
  disposeSourceCache();
  renderer?.dispose();
  renderer = null;
});

watch(sourceLoadKey, () => reloadModels());
watch(() => props.manifest, () => syncSceneState(), { deep: true });
watch(() => props.selectedInstanceId, () => syncSceneState());
watch(() => (props.invalidInstanceIds || []).join(","), () => syncSceneState());
watch(transformMode, (mode) => setTransformMode(mode));
watch([plateDimensions, printableRegion], () => {
  rebuildPlate();
  fitCamera();
}, { deep: true });
</script>

<template>
  <div ref="wrapRef" class="slicer-plate-preview">
    <canvas ref="canvasRef" aria-label="切片工作台 3D 打印板" @pointerdown="handlePointerDown" @contextmenu="handleContextMenu"></canvas>
    <div class="slicer-plate-spec">可打印区域 {{ Math.round(plateDimensions.width) }} × {{ Math.round(plateDimensions.depth) }} mm</div>
    <div class="slicer-view-tools" aria-label="模型变换工具">
      <el-tooltip content="移动模型" placement="bottom">
        <button type="button" :class="{ active: transformMode === 'translate' }" :disabled="!selectedInstanceId" aria-label="移动模型" @click="setTransformMode('translate')">
          <el-icon><Rank /></el-icon>
        </button>
      </el-tooltip>
      <el-tooltip content="旋转模型" placement="bottom">
        <button type="button" :class="{ active: transformMode === 'rotate' }" :disabled="!selectedInstanceId" aria-label="旋转模型" @click="setTransformMode('rotate')">
          <el-icon><RefreshRight /></el-icon>
        </button>
      </el-tooltip>
      <el-tooltip content="缩放模型" placement="bottom">
        <button type="button" :class="{ active: transformMode === 'scale' }" :disabled="!selectedInstanceId" aria-label="缩放模型" @click="setTransformMode('scale')">
          <el-icon><ScaleToOriginal /></el-icon>
        </button>
      </el-tooltip>
      <span aria-hidden="true"></span>
      <el-tooltip content="聚焦当前打印盘" placement="bottom">
        <button type="button" aria-label="聚焦当前打印盘" @click="fitCamera">
          <el-icon><Aim /></el-icon>
        </button>
      </el-tooltip>
      <el-tooltip content="重置模型变换" placement="bottom">
        <button type="button" :disabled="!selectedInstanceId" aria-label="重置模型变换" @click="resetSelectedTransform">
          <el-icon><RefreshLeft /></el-icon>
        </button>
      </el-tooltip>
    </div>
    <div v-if="loading" class="slicer-plate-overlay">加载模型中</div>
    <div v-else-if="!instances.length" class="slicer-plate-overlay is-empty">当前盘暂无模型</div>
    <div v-if="errorText" class="slicer-plate-error">{{ errorText }}</div>
  </div>
</template>

<style scoped>
.slicer-plate-preview {
  --slicer-preview-height: 680px;
  position: relative;
  flex: 0 0 var(--slicer-preview-height);
  height: var(--slicer-preview-height);
  min-height: var(--slicer-preview-height);
  max-height: var(--slicer-preview-height);
  box-sizing: border-box;
  contain: layout paint;
  overflow: hidden;
  border: 1px solid #d3dce7;
  border-radius: 8px;
  background-color: #eef3f8;
  background-image:
    linear-gradient(rgba(148, 163, 184, 0.08) 1px, transparent 1px),
    linear-gradient(90deg, rgba(148, 163, 184, 0.08) 1px, transparent 1px);
  background-size: 24px 24px;
}

.slicer-plate-preview canvas {
  width: 100%;
  height: 100%;
  min-height: 0;
  display: block;
}

.slicer-plate-spec,
.slicer-plate-overlay {
  position: absolute;
  top: 14px;
  padding: 7px 11px;
  border: 1px solid #d3dce7;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.92);
  color: #475569;
  font-size: 12px;
  line-height: 1;
  backdrop-filter: blur(8px);
}

.slicer-view-tools {
  position: absolute;
  top: 14px;
  right: 14px;
  display: grid;
  grid-template-columns: repeat(3, 34px) 1px repeat(2, 34px);
  align-items: center;
  gap: 4px;
  padding: 4px;
  border: 1px solid #d3dce7;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.94);
  box-shadow: 0 8px 20px rgba(51, 65, 85, 0.1);
  backdrop-filter: blur(8px);
}

.slicer-view-tools > span {
  width: 1px;
  height: 22px;
  background: #dce3ec;
}

.slicer-view-tools button {
  display: inline-grid;
  place-items: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: #475569;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;
}

.slicer-view-tools button:hover:not(:disabled),
.slicer-view-tools button.active {
  border-color: #9dc1e8;
  background: #e8f2fc;
  color: #145da0;
}

.slicer-view-tools button:disabled {
  color: #b8c1cd;
  cursor: not-allowed;
}

.slicer-plate-spec {
  left: 14px;
  font-variant-numeric: tabular-nums;
}

.slicer-plate-overlay {
  left: 50%;
  transform: translateX(-50%);
}

.slicer-plate-overlay.is-empty {
  top: 50%;
  transform: translate(-50%, -50%);
}

.slicer-plate-error {
  position: absolute;
  left: 14px;
  right: 14px;
  bottom: 14px;
  padding: 9px 11px;
  border: 1px solid #fecaca;
  border-radius: 8px;
  background: rgba(255, 245, 245, 0.94);
  color: #b42318;
  font-size: 12px;
}

@media (max-width: 1280px) {
  .slicer-plate-preview {
    --slicer-preview-height: 620px;
  }
}

@media (max-width: 860px) {
  .slicer-plate-preview {
    --slicer-preview-height: 520px;
  }
}
</style>
