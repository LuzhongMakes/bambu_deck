declare module 'gcode-parser' {
  export function parseLine(line: string): { words: [string, number][] };
}
