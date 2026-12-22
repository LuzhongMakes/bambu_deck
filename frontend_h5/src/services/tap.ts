// Never treat a tag, query parameter or return URL as navigation instructions.
export function tapCode(value: unknown): string {
  return typeof value === 'string' && /^[\w-]{22}$/.test(value) ? value : '';
}
export function afterLogin(value: unknown) {
  const code = tapCode(value);
  return code ? `/pages/printer/index?tag=${code}` : '/pages/home/index';
}
