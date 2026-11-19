// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

const MIN_WIDTH = 70;

// Resizes a repeating table's column by dragging its header's edge. While
// dragging the cells are widened directly, a frame at a time; done gets the
// final width once, on mouseup.
export function useAppBuilderColumnResize() {
    function startResize(sectionId, columnName, initialWidth, event, done) {
        const initialX = event.clientX;
        let currentWidth = initialWidth;
        let rafId = null;

        const selector = `[data-section-id="${sectionId}"] [data-column-name="${columnName}"]`;

        const handleMouseMove = (e) => {
            currentWidth = Math.max(MIN_WIDTH, initialWidth + e.clientX - initialX);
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
            done(currentWidth);
        };

        window.addEventListener("mousemove", handleMouseMove);
        window.addEventListener("mouseup", handleMouseUp);
    }

    return { startResize, MIN_WIDTH };
}
