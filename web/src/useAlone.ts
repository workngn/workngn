import { createContext, useContext } from "react";

export const Alone = createContext(false);

export function useAlone() {
  return useContext(Alone);
}
