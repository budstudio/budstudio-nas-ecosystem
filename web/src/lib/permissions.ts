/**
 * Mirrors internal/permissions.Match from the Go backend.
 * Supported patterns: exact, "*", "module:*" and "*:level". Default-deny.
 */
export function permissionMatches(pattern: string, required: string): boolean {
  if (pattern === "*" || pattern === required) {
    return true;
  }
  const patternParts = pattern.split(":");
  const requiredParts = required.split(":");
  if (patternParts.length !== 2 || requiredParts.length !== 2) {
    return false;
  }
  const [pModule, pLevel] = patternParts;
  const [rModule, rLevel] = requiredParts;
  if (pModule === undefined || pLevel === undefined || rModule === undefined || rLevel === undefined) {
    return false;
  }
  if (pLevel !== "*" && pLevel !== rLevel) {
    return false;
  }
  return pModule === "*" || pModule === rModule;
}

export function can(granted: readonly string[], required: string): boolean {
  return granted.some((pattern) => permissionMatches(pattern, required));
}

export function canAny(granted: readonly string[], required: readonly string[]): boolean {
  return required.some((permission) => can(granted, permission));
}
