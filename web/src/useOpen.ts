import { useEffect, useRef } from "react";

/**
 * Whether a part is still on the page. A form can be closed while its answer is on the way, and
 * then the answer must not close or change what was opened since.
 */
export function useOpen() {
  const open = useRef(false);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);
  return open;
}
