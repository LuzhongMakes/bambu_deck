export const legend = [
  ['外墙', '#007965'], ['内墙', '#267bc0'], ['填充', '#d87812'], ['表面', '#bc536b'],
  ['支撑', '#8562bd'], ['桥接', '#119baa'], ['其他', '#606e83'], ['空驶', '#9caaba']
] as const;
export const travel = legend.length - 1;
export type Layer = { z: number; start: number; end: number; moves: number; distance: number };
export type Paths = { positions: Float32Array; kinds: Uint8Array; layers: Layer[]; inferred: boolean };

