import type { HealthView } from "./health";

export function createVersionNotice() {
  let first: string | undefined;
  let dismissed: string | undefined;

  return {
    check(health: HealthView) {
      if (health.kind !== "ok") return;
      const version = health.version.trim();
      if (!version || version === "dev") return;
      first ??= version;
      if (version !== first && version !== dismissed) return version;
    },
    dismiss(version: string) {
      dismissed = version;
    },
  };
}
