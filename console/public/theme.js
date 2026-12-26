(() => {
  try {
    const kept = localStorage.getItem("inbox.theme");
    if (kept === "light" || kept === "dark") document.documentElement.dataset.theme = kept;
  } catch {}
})();
