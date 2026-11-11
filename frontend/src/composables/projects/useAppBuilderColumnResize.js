// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

// Lets a repeating section's table columns be resized by dragging their
// header's edge, in the Preview tab. Mirrors useColumnResize.js's drag
// pattern (DOM-mutate a frame at a time while dragging, commit once on
// mouseup) but keyed by section id + field name instead of a single
// table's header/width arrays, since AppBuilderView.vue renders one table
// per repeating section on the same page.
export function useAppBuilderColumnResize() {
    function startResize(sectionId, field, defaultWidth, event) {
        const initialX = event.clientX;
        const initialWidth = field.columnWidthPx || defaultWidth;
        let currentWidth = initialWidth;
        let rafId = null;

        const selector = `[data-section-id="${sectionId}"] [data-column-name="${field.name}"]`;

        const handleMouseMove = (e) => {
            const dx = e.clientX - initialX;

            currentWidth = Math.max(70, initialWidth + dx);
            if (rafId) cancelAnimationFrame(rafId);
            rafId = requestAnimationFrame(() => {
                const styleWidth = `${currentWidth}px`;

                document.querySelectorAll(selector).forEach((el) => {
                    el.style.width = styleWidth;
                    el.style.minWidth = styleWidth;
                });
                rafId = null;
            });
        };

        const handleMouseUp = () => {
            if (rafId) cancelAnimationFrame(rafId);
            window.removeEventListener("mousemove", handleMouseMove);
            window.removeEventListener("mouseup", handleMouseUp);
            field.columnWidthPx = currentWidth;
        };

        window.addEventListener("mousemove", handleMouseMove);
        window.addEventListener("mouseup", handleMouseUp);
    }

    return { startResize };
}
