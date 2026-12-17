import { createContext, useContext } from "react";

export type PeekTarget = {
  type: string;
  id: string;
  name?: string;
  onCollapse?: () => void;
  onDismiss?: () => void;
};

export type PeekContextValue = {
  expand: (target: PeekTarget) => void;
  collapse: () => void;
  dismiss: () => void;
};

export const PeekContext = createContext<PeekContextValue | null>(null);

export function usePeek() {
  return useContext(PeekContext);
}
