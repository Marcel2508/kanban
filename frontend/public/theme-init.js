// Applies the saved colour mode (see src/features/theme/mode.ts) before the first paint, so the
// page never flashes in the wrong theme. A plain external script: the CSP forbids inline ones.
(function () {
  try {
    var mode = localStorage.getItem('kanban:color-mode')
    var dark = mode === 'dark' || (mode !== 'light' && window.matchMedia('(prefers-color-scheme: dark)').matches)
    document.documentElement.setAttribute('data-theme', dark ? 'dark' : 'light')
    // status bar of the home-screen app: the colour of the mobile top bar (--sidebar)
    var meta = document.querySelector('meta[name="theme-color"]')
    if (meta) meta.setAttribute('content', dark ? '#121317' : '#f2f3f6')
  } catch (e) {
    // storage or matchMedia unavailable: the app sets the attribute once it starts
  }
})()
