"use client";

import { createContext, useContext, useState, type ReactNode } from "react";

export type HistoricalNewsContext = { id: string; asOf: number };

type WorkbenchContextValue = {
  news: HistoricalNewsContext | undefined;
  setNews: (context: HistoricalNewsContext | undefined) => void;
};

const WorkbenchContext = createContext<WorkbenchContextValue | null>(null);

export function WorkbenchProvider({ children }: { children: ReactNode }) {
  const [news, setNews] = useState<HistoricalNewsContext>();
  return <WorkbenchContext.Provider value={{ news, setNews }}>{children}</WorkbenchContext.Provider>;
}

export function useWorkbenchContext() {
  const context = useContext(WorkbenchContext);
  if (!context) throw new Error("WorkbenchProvider is missing");
  return context;
}
