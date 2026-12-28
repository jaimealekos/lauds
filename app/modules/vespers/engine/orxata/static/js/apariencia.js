// Día o noche, según lo elegido en los Ajustes de lauds, que comparte origen y almacén con esta
// página. Va en la cabecera y sin type="module" para aplicarse antes de pintar. La clave y los
// valores son los de core/web/js/apariencia.js.
(function () {
  const systemDay = matchMedia("(prefers-color-scheme: light)");
  function apply() {
    const chosen = localStorage.getItem("lauds.apariencia");
    const day = chosen === "dia" || (chosen !== "noche" && systemDay.matches);
    document.documentElement.dataset.mode = day ? "day" : "night";
  }
  systemDay.addEventListener("change", apply);
  window.addEventListener("storage", apply);
  apply();
})();
