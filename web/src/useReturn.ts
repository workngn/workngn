import { useEffect, useRef } from "react";

/** Calls onReturn when the person comes back to this tab, because things may have changed. */
export function useReturn(onReturn: () => void) {
  const latest = useRef(onReturn);
  useEffect(() => {
    latest.current = onReturn;
  });
  useEffect(() => {
    const check = () => {
      if (document.visibilityState === "visible") latest.current();
    };
    window.addEventListener("focus", check);
    document.addEventListener("visibilitychange", check);
    return () => {
      window.removeEventListener("focus", check);
      document.removeEventListener("visibilitychange", check);
    };
  }, []);
}
