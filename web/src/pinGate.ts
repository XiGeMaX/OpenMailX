export function allowsPINGateRequest(path: string): boolean {
  return (
    (path.startsWith("/api/v1/auth/") && !path.endsWith("/activity")) ||
    path === "/fnos/pin/reset" ||
    path === "/fnos/pin/unlock"
  );
}
