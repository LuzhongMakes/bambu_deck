<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue';
import * as THREE from 'three';
import { ThreeMFLoader } from 'three/examples/jsm/loaders/3MFLoader.js';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { STLExporter } from 'three/examples/jsm/exporters/STLExporter.js';
import { unzipSync, strFromU8 } from 'fflate';
const props = defineProps<{versionId:number;plate:number;single:boolean;model?:string}>();
const host=ref<HTMLDivElement>();const error=ref('');const busy=ref(true);const label=ref('');const hidden=ref(0);
const scene=new THREE.Scene();const controller=new AbortController();const objects:THREE.Object3D[]=[];
let renderer:THREE.WebGLRenderer|undefined,controls:OrbitControls|undefined,observer:ResizeObserver|undefined;
const camera=new THREE.PerspectiveCamera(39,1,0.1,10000);let selected:THREE.Object3D|undefined;
function draw(){renderer?.render(scene,camera)}
function select(obj?:THREE.Object3D){
  selected=obj;label.value='';
  for(const part of objects)part.traverse(m=>{if(m instanceof THREE.Mesh)m.material.color.set(part===obj?0x008968:0x6485a2)});
  if(obj){const size=new THREE.Box3().setFromObject(obj).getSize(new THREE.Vector3());label.value=obj.name+' · '+size.toArray().map(v=>v.toFixed(1)).join(' × ')+' mm'}draw();
}
function pick(e:MouseEvent){if(!renderer)return;const r=renderer.domElement.getBoundingClientRect();const ray=new THREE.Raycaster();ray.setFromCamera(new THREE.Vector2(2*(e.clientX-r.left)/r.width-1,1-2*(e.clientY-r.top)/r.height),camera);let hit:THREE.Object3D|undefined=ray.intersectObjects(objects.filter(o=>o.visible),true)[0]?.object;while(hit&&!objects.includes(hit))hit=hit.parent||undefined;select(hit)}
function hide(){if(selected){selected.visible=false;hidden.value++;select()}}
function showAll(){for(const o of objects)o.visible=true;hidden.value=0;draw()}
function download(){if(!selected)return;const part=selected.clone();const b=new THREE.Box3().setFromObject(part);const c=b.getCenter(new THREE.Vector3());part.position.sub(new THREE.Vector3(c.x,c.y,b.min.z));part.updateMatrixWorld(true);const data=new STLExporter().parse(part,{binary:true});const a=document.createElement('a');a.href=URL.createObjectURL(new Blob([new Uint8Array(data.buffer as ArrayBuffer)]));a.download=part.name+'.stl';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000)}
function plateItems(raw:ArrayBuffer){
  const files=unzipSync(new Uint8Array(raw),{filter:f=>/^metadata\/model_settings.config$|^3d\/3dmodel.model$/i.test(f.name)&&f.originalSize<128*1024*1024});
  function xml(path:string){const key=Object.keys(files).find(n=>n.toLowerCase()===path);return new DOMParser().parseFromString(key?strFromU8(files[key]):'<empty/>','application/xml')}
  const config=xml('metadata/model_settings.config');const build=xml('3d/3dmodel.model');
  const meta=(e:Element,key:string)=>e.querySelector(':scope > metadata[key="'+key+'"]')?.getAttribute('value');
  const plate=Array.from(config.querySelectorAll('plate')).find((p,i)=>Number(meta(p,'plater_id')||meta(p,'plate_id')||i+1)===props.plate);
  const wanted=Array.from(plate?.querySelectorAll('model_instance')||[]);
  const seen=new Map<string,number>();const names=new Map<number,string>();
  Array.from(build.querySelectorAll('build > item')).forEach((e,i)=>{const id=e.getAttribute('objectid')||'';const k=seen.get(id)||0;seen.set(id,k+1);if(!wanted.length? !props.single : !wanted.some(w=>meta(w,'object_id')===id&&Number(meta(w,'instance_id')||0)===k))return;
    const object=Array.from(config.querySelectorAll('object')).find(o=>o.getAttribute('id')===id);names.set(i,(object&&meta(object,'name'))||'对象 '+(i+1))});return names;
}
onMounted(async()=>{try{
  const response=await fetch('/api/model-versions/'+props.versionId+'/source',{signal:controller.signal});if(!response.ok)throw Error('读取版本失败');const raw=await response.arrayBuffer();if(controller.signal.aborted)return;
  const names=plateItems(raw);if(!names.size)throw Error('当前盘没有可预览的模型对象');const source=new ThreeMFLoader().parse(raw);
  const bounds=new THREE.Box3();source.children.forEach((part,index)=>{if(!names.has(index))return;part.name=names.get(index)!;part.traverse(m=>{if(m instanceof THREE.Mesh){m.material=new THREE.MeshStandardMaterial({color:0x6485a2,roughness:0.75,side:THREE.DoubleSide});if(!m.geometry.attributes.normal)m.geometry.computeVertexNormals()}});objects.push(part);bounds.expandByObject(part)});
  if(bounds.isEmpty())throw Error('当前版本未保留可用网格');const center=bounds.getCenter(new THREE.Vector3());const size=bounds.getSize(new THREE.Vector3());
  for(const p of objects){p.position.sub(new THREE.Vector3(center.x,center.y,bounds.min.z));scene.add(p)}
  const bed=props.model==='A1MINI'?180:props.model==='X1E'||props.model?.startsWith('P')||props.model?.startsWith('X')||props.model==='A1'?256:Math.max(size.x,size.y,200)*1.15;
  const grid=new THREE.GridHelper(bed,20,0x91a5b2,0xd0dce2);grid.rotation.x=Math.PI/2;grid.position.z=-0.1;scene.add(grid);
  scene.background=new THREE.Color(0xf3f7f9);scene.add(new THREE.AmbientLight(0xffffff,1.6));const sun=new THREE.DirectionalLight(0xffffff,2.2);sun.position.set(2,-3,5);scene.add(sun);
  const el=host.value!;renderer=new THREE.WebGLRenderer({antialias:true,preserveDrawingBuffer:true});renderer.setPixelRatio(Math.min(devicePixelRatio,2));el.append(renderer.domElement);camera.up.set(0,0,1);const d=Math.max(16,size.length())*1.75;camera.position.set(d*.55,-d*.74,d*.76+size.z/2);
  controls=new OrbitControls(camera,renderer.domElement);controls.target.set(0,0,size.z/2);controls.update();controls.addEventListener('change',draw);
  observer=new ResizeObserver(()=>{if(!el.clientWidth||!el.clientHeight)return;renderer?.setSize(el.clientWidth,el.clientHeight,false);camera.aspect=el.clientWidth/el.clientHeight;camera.updateProjectionMatrix();draw()});observer.observe(el);
}catch(e){error.value=e instanceof Error?e.message:'无法加载模型'}finally{busy.value=false}});
onBeforeUnmount(()=>{controller.abort();observer?.disconnect();controls?.dispose();scene.traverse(o=>{if(o instanceof THREE.Mesh||o instanceof THREE.LineSegments){o.geometry.dispose();for(const m of [o.material].flat())m.dispose()}});renderer?.dispose();renderer?.forceContextLoss()});
</script>
<template><div class="lib-scene"><div ref="host" class="lib-view" @click="pick" @contextmenu.prevent="pick"/><span v-if="busy||error" class="scene-note">{{error||'正在解析模型…'}}</span><div class="scene-actions"><span>{{label}}</span><el-button v-if="label" size="small" @click="hide">隐藏对象</el-button><el-button v-if="label" size="small" @click="download">导出 STL</el-button><el-button v-if="hidden" size="small" @click="showAll">显示全部</el-button></div></div></template>
<style scoped>.lib-scene,.lib-view,.scene-note{position:absolute;inset:0}.lib-view :deep(canvas){width:100%;height:100%;display:block}.scene-note{display:grid;place-items:center}.scene-actions{position:absolute;bottom:12px;left:10px;right:10px;display:flex;align-items:center;flex-wrap:wrap;gap:5px}.scene-actions span:not(:empty){background:white;padding:5px 9px;overflow-wrap:anywhere;font-size:12px}</style>
