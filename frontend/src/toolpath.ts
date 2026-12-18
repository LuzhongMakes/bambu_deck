import { parseLine } from 'gcode-parser';

import { travel, type Layer, type Paths } from './toolpathTypes.ts';

function feature(label: string) {
  if (/custom|machine start|machine end/i.test(label)) return -1;
  if (/support/i.test(label)) return 4;
  if (/bridge/i.test(label)) return 5;
  if (/outer wall|external perimeter|wall-outer|overhang wall/i.test(label)) return 0;
  if (/inner wall|perimeter|wall-inner/i.test(label)) return 1;
  if (/surface|skin|ironing/i.test(label)) return 3;
  if (/infill|fill/i.test(label)) return 2;
  return 6;
}

// Bambu/Orca mark the layer before any z-hop. For unmarked files only deposition changes layer.
const marker = /^;\s*(?:CHANGE_LAYER\b|LAYER_CHANGE\b|LAYER:\s*-?\d+|layer num\/total_layer_count:)/im;
const boundary = /^;\s*(?:CHANGE_LAYER\b|LAYER_CHANGE\b|LAYER:\s*-?\d+)/im;
const tau = Math.PI * 2;
export function parsePaths(text: string): Paths {
  const marked = boundary.test(text);
  const inferred = !marked && !marker.test(text);
  let positions = new Float32Array(6 * 8192), kinds = new Uint8Array(8192);
  const layers: Layer[] = [];
  let count = 0, kind = 6, active = inferred, next = true, height: number | undefined;
  let x = 0, y = 0, z = 0, e = 0, relative = false, relativeE = false, unit = 1;
  let pendingTravel = 0;
  function segment(ax:number, ay:number, az:number, bx:number, by:number, bz:number, role:number) {
    if (count >= 2_000_000) throw Error('路径超过 200 万段，请在切片软件中预览');
    if (count === kinds.length) {
      const p = new Float32Array(positions.length * 2), k = new Uint8Array(kinds.length * 2);
      p.set(positions); k.set(kinds); positions = p; kinds = k;
    }
    const i = count * 6;
    positions[i] = ax; positions[i+1] = ay; positions[i+2] = az;
    positions[i+3] = bx; positions[i+4] = by; positions[i+5] = bz;
    kinds[count++] = role;
  }
  let cursor = 0;
  while (cursor < text.length) {
    const end = text.indexOf('\n', cursor);
    const line = text.slice(cursor, end < 0 ? text.length : end).trim();
    cursor = end < 0 ? text.length : end + 1;
    if (!line) continue;
    if (line[0] === ';') {
      if ((marked ? boundary : marker).test(line)) {
        active = true; next = true; height = undefined; kind = 6; pendingTravel = count;
      } else if (/^;\s*(Z_HEIGHT|Z):/i.test(line)) {
        const h = parseFloat(line.slice(line.indexOf(':') + 1));
        if (Number.isFinite(h)) height = h;
      } else if (/^;\s*(FEATURE|TYPE):/i.test(line)) {
        kind = feature(line.slice(line.indexOf(':') + 1));
      }
      continue;
    }
    if (!/^(?:N\d+\s*)?(?:G0*(?:[0123]|2[01]|9[012])|M8[23])(?![\d.])/i.test(line)) continue;
    const words = parseLine(line.split(';',1)[0].toUpperCase()).words;
    if (!words.length) continue;
    const args: Record<string,number> = {};
    for (const [key,value] of words) if (Number.isFinite(value)) args[key] = value;
    if (args.M === 82 || args.M === 83) { relativeE = args.M === 83; continue; }
    const g = args.G;
    if (g === 90 || g === 91) { relative = g === 91; relativeE = relative; continue; }
    if (g === 20 || g === 21) { unit = g === 20 ? 25.4 : 1; continue; }
    if (g === 92) {
      if ('X' in args) x = args.X * unit;
      if ('Y' in args) y = args.Y * unit;
      if ('Z' in args) z = args.Z * unit;
      if ('E' in args) e = args.E * unit;
      continue;
    }
    if (![0,1,2,3].includes(g)) continue;
    const ax = x, ay = y, az = z, ae = e;
    if ('X' in args) x = args.X * unit + (relative ? x : 0);
    if ('Y' in args) y = args.Y * unit + (relative ? y : 0);
    if ('Z' in args) z = args.Z * unit + (relative ? z : 0);
    if ('E' in args) e = args.E * unit + (relativeE ? e : 0);
    const arc = g === 2 || g === 3;
    if (!active || kind < 0 || (!arc && ax === x && ay === y)) continue;
    const deposit = e > ae + 1e-8;
    let layer = layers[layers.length - 1];
    if (deposit && (next || (inferred && Math.abs(z - layer.z) > 0.001))) {
      if (layers.length >= 20000) throw Error('层数超出预览范围');
      const start = layers.length ? pendingTravel : count;
      if (layer) layer.end = start;
      layer = { z: height ?? z, start, end: count, moves: 0, distance: 0 };
      layers.push(layer); next = false;
    }
    if (!layer) continue;
    const role = deposit ? kind : travel;
    let px = ax, py = ay, pz = az;
    function add(nx:number, ny:number, nz:number) {
      segment(px, py, pz, nx, ny, nz, role);
      if (deposit) layer.distance += Math.hypot(nx-px, ny-py, nz-pz);
      px = nx; py = ny; pz = nz;
    }
    if (arc) {
      let cx = ax + (args.I || 0)*unit, cy = ay + (args.J || 0)*unit;
      if ('R' in args) {
        const dx=x-ax, dy=y-ay, chord=Math.hypot(dx,dy), radius=args.R*unit;
        if (!chord || chord > 2*Math.abs(radius)+0.001) throw Error('无法解析圆弧半径');
        const offset = Math.sqrt(Math.max(0,radius*radius-chord*chord/4))/chord * (g===2?-1:1) * Math.sign(radius);
        cx = (ax+x)/2 - dy*offset; cy = (ay+y)/2 + dx*offset;
      }
      const radius = Math.hypot(ax-cx,ay-cy);
      if (!radius) throw Error('圆弧缺少有效的圆心坐标');
      const angle = Math.atan2(ay-cy,ax-cx);
      let sweep = Math.atan2(y-cy,x-cx)-angle;
      if (g===2 && sweep>=0) sweep-=tau;
      if (g===3 && sweep<=0) sweep+=tau;
      const steps = Math.min(1024,Math.ceil(Math.abs(sweep)*Math.max(6,Math.sqrt(radius/0.24))));
      for (let j=1;j<steps;j++) {
        const a = angle+sweep*j/steps;
        add(cx+radius*Math.cos(a),cy+radius*Math.sin(a),az+(z-az)*j/steps);
      }
    }
    add(x,y,z);
    if (deposit) { layer.moves++; pendingTravel = count; }
    layer.end = count;
  }
  if (!layers.length) throw Error('该盘没有可预览的挤出路径');
  return { positions: positions.subarray(0,count*6), kinds: kinds.subarray(0,count), layers, inferred };
}
