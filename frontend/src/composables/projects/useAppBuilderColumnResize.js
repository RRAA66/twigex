// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

const MIN_WIDTH = 70;

// Resizes a repeating table's column by dragging its header's edge: move hears
// of the width a frame at a time while dragging, done of the final width
// once, on mouseup.
export function useAppBuilderColumnResize() {
    function startResize(initialWidth, event, move, done) {
        const initialX = event.clientX;
        let currentWidth = initialWidth;
        let rafId = null;

        const handleMouseMove = (e) => {
            currentWidth = Math.max(MIN_WIDTH, initialWidth + e.clientX - initialX);
            if (rafId) cancelAnimationFrame(rafId);
            rafId = requestAnimationFrame(() => {
                move(currentWidth);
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
