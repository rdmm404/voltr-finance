// Redraws the forecast as a setting changes. Without this the form's Update
// button does the same with a page load.
(() => {
  const form = document.getElementById("what-if");
  if (!form || !window.fetch) return;
  form.classList.add("live");
  let timer, request, redraw = false;
  // Only what the address already holds or has been touched is asked for, so
  // that everything else follows the plan or the chosen scenario.
  const touched = new Set();

  const address = () => {
    const present = new URLSearchParams(location.search);
    const query = new URLSearchParams();
    for (const field of form.elements) {
      if (!field.name || field.name.startsWith("was_") || field.value === "") continue;
      if (field.type === "radio" && !field.checked) continue;
      if (present.has(field.name) || touched.has(field.name)) query.set(field.name, field.value);
    }
    if (query.get("s") === "0") query.delete("s");
    const text = query.toString();
    return form.getAttribute("action") + (text ? "?" + text : "");
  };

  const update = async () => {
    const url = address();
    request?.abort();
    request = new AbortController();
    form.setAttribute("aria-busy", "true");
    try {
      const response = await fetch(url, { signal: request.signal });
      if (!response.ok) throw new Error(response.status);
      const page = new DOMParser().parseFromString(await response.text(), "text/html");
      const open = [...document.querySelectorAll("details[open][id]")].map((d) => d.id);
      // The sliders stay put while one is dragged. A scenario or switch changes
      // what they start from, so then the whole panel is redrawn.
      const whole = redraw;
      const focused = whole && form.contains(document.activeElement) ? document.activeElement : null;
      for (const id of ["forecast-top", "forecast-rest", whole ? "what-if-body" : "goal-order"]) {
        const next = page.getElementById(id);
        if (!next) throw new Error("unexpected page");
        document.getElementById(id).replaceWith(next);
      }
      redraw = false;
      if (focused?.name) {
        const again = focused.type === "radio" ? `[value="${CSS.escape(focused.value)}"]` : "";
        form.querySelector(`[name="${CSS.escape(focused.name)}"]${again}`)?.focus();
      }
      for (const id of open) document.getElementById(id)?.setAttribute("open", "");
      history.replaceState(null, "", url);
      form.removeAttribute("aria-busy");
    } catch (error) {
      if (error.name !== "AbortError") location.assign(url);
    }
  };

  const soon = (wait) => {
    clearTimeout(timer);
    timer = setTimeout(update, wait);
  };

  const changed = (event) => {
    const field = event.target;
    touched.add(field.name);
    if (field.type !== "range") redraw = true;
    const output = field.type === "range" && field.parentElement.querySelector("output");
    if (output) {
      output.textContent = output.dataset.prefix + Number(field.value).toLocaleString("en-CA", { maximumFractionDigits: 1 }) + output.dataset.suffix;
    }
    soon(field.type === "range" ? 200 : 0);
  };
  // Some selects and radios only report "change"; the debounce absorbs both.
  form.addEventListener("input", changed);
  form.addEventListener("change", changed);
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    soon(0);
  });
})();
