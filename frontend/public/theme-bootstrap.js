// Applies the stored theme before the first paint. An external file, because
// the server's Content-Security-Policy allows no inline scripts.
(() => {
  let mode = "system";
  try {
    const stored = localStorage.getItem("dltree:theme");
    if (stored === "light" || stored === "dark" || stored === "system") mode = stored;
  } catch {
    // Storage blocked: follow the system.
  }
  const dark = mode === "dark" || (mode === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("dark", dark);
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute("content", dark ? "#1a1715" : "#f7f3ed");
})();
