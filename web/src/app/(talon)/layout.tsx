import { WorkbenchShell } from "@/components/talon/workbench-shell"
import { WorkspaceProvider } from "@/hooks/use-workspace"

export default function TalonLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <WorkspaceProvider>
      <WorkbenchShell>{children}</WorkbenchShell>
    </WorkspaceProvider>
  )
}
