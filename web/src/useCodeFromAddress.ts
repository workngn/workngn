import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";

/**
 * Takes the secret code out of the address at once, so it doesn't stay on the screen or in the
 * browser's history. The result is undefined for a moment, and empty if there was no code.
 */
export function useCodeFromAddress(): string | undefined {
  const { hash, pathname } = useLocation();
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  useEffect(() => {
    if (!hash) return;
    setCode(hash.slice(1));
    navigate(pathname, { replace: true });
  }, [hash, pathname, navigate]);
  return hash ? undefined : code;
}
