import { useRef, type ReactNode } from 'react';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';

interface EntrySheetProps {
  title: string;
  saving: boolean;
  onClose: () => void;
  children: ReactNode;
}

export function EntrySheet({ title, saving, onClose, children }: EntrySheetProps) {
  const trigger = useRef(document.activeElement);
  return <Sheet open onOpenChange={(open) => { if (!open && !saving) onClose(); }}>
    <SheetContent className="desk-sheet" aria-describedby={undefined} showCloseButton={!saving}
      onCloseAutoFocus={(event) => {
        if (trigger.current instanceof HTMLElement && trigger.current.isConnected) {
          event.preventDefault();
          trigger.current.focus();
        }
      }}>
      <SheetHeader><SheetTitle>{title}</SheetTitle></SheetHeader>
      <div className="desk-sheet-body">{children}</div>
    </SheetContent>
  </Sheet>;
}
