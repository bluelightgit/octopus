'use client';

import { useState } from 'react';
import { HelpCircle } from 'lucide-react';
import {
    autoUpdate, flip, FloatingPortal, offset, shift, useClick, useDismiss, useFloating,
    useFocus, useHover, useInteractions, useRole,
} from '@floating-ui/react';

export function HelpTip({ label, children }: { label: string; children: string }) {
    const [open, onOpenChange] = useState(false);
    const { context, refs: { setReference, setFloating }, floatingStyles } = useFloating({
        open, onOpenChange, placement: 'top', whileElementsMounted: autoUpdate,
        middleware: [offset(8), flip(), shift({ padding: 12 })],
    });
    const { getReferenceProps, getFloatingProps } = useInteractions([
        useHover(context, { mouseOnly: true }),
        useFocus(context),
        useClick(context, { ignoreMouse: true }),
        useDismiss(context),
        useRole(context, { role: 'tooltip' }),
    ]);

    return (
        <>
            <button
                type="button"
                ref={setReference}
                aria-label={label}
                className="-my-1 inline-flex shrink-0 cursor-help rounded-full p-1 text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                {...getReferenceProps()}
            >
                <HelpCircle className="size-3.5" />
            </button>
            {open && (
                <FloatingPortal>
                    <div
                        ref={setFloating}
                        style={floatingStyles}
                        className="pointer-events-none z-[70] max-w-[min(18rem,calc(100vw-1.5rem))] rounded-xl border bg-popover px-3 py-2 text-xs leading-5 whitespace-pre-line text-popover-foreground shadow-md [overflow-wrap:anywhere]"
                        {...getFloatingProps()}
                    >
                        {children}
                    </div>
                </FloatingPortal>
            )}
        </>
    );
}
