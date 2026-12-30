// jsdom has no layout, pointer capture or resize notifications. Keep Radix
// selection, focus and real event dispatch active in component tests.
for (const key of ['scrollIntoView', 'hasPointerCapture', 'releasePointerCapture']) {
  if (typeof Element !== 'undefined' && !(key in Element.prototype)) {
    Object.defineProperty(Element.prototype, key, { configurable: true, value: () => false })
  }
}
if (typeof window !== 'undefined' && !globalThis.ResizeObserver) {
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
}
