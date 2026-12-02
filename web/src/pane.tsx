import { createContext, useContext } from "react";

// Each top-level section (Chat, Mail, …) stays mounted while another one is
// on screen, so switching back finds it as it was. A page inside a hidden
// section reads this to behave as if the browser tab were hidden.

const PaneActive = createContext(true);

export const PaneActiveProvider = PaneActive.Provider;

/** False while this page's section is kept alive behind another one. */
export function usePaneActive(): boolean {
  return useContext(PaneActive);
}
