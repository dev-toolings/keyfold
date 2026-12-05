// Applies the saved theme before the first paint (see src/lib/theme.ts).
// A file, not an inline script: the server's Content-Security-Policy blocks inline scripts.
if (localStorage.getItem("keyfold.theme") === "dark") {
  document.documentElement.classList.add("dark");
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", "#121212");
}
