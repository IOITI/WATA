// The chart on screen as a picture, for a question asked of the AI agent from the page it is on (a run's day):
// taken at once, while the chart has the size the operator sees (the agent's sheet narrows the page), then made
// a PNG file the composer attaches as any other.

/** What a chart gives of itself now: a canvas of what it shows, or null while it has nothing to show. */
export type ChartSnapshot = () => HTMLCanvasElement | null

/** A canvas as a PNG file named after what it shows; null when the browser could not make one. */
export function canvasFile(canvas: HTMLCanvasElement, name: string): Promise<File | null> {
  return new Promise((resolve) => {
    try {
      canvas.toBlob((blob) => resolve(blob ? new File([blob], name, { type: 'image/png' }) : null), 'image/png')
    } catch {
      resolve(null)
    }
  })
}
