"use strict";
// Extras only: every page works without this file.

for (const input of document.querySelectorAll("input[data-filter]")) {
  input.parentElement.hidden = false;
  const list = document.querySelector(input.dataset.filter);
  input.addEventListener("input", () => {
    const want = input.value.trim().toLowerCase();
    for (const row of list.children) {
      const name = row.querySelector("summary") || row;
      row.hidden = !name.textContent.toLowerCase().includes(want);
    }
  });
  // Enter must not send the form while someone is still searching.
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") e.preventDefault(); });
}

const job = document.getElementById("job");
if (job && job.dataset.running === "true") {
  const bar = document.getElementById("bar");
  const size = (n) => n >= 1e9 ? (n / 1e9).toFixed(1) + " GB" : n >= 1e6 ? (n / 1e6).toFixed(1) + " MB" : Math.round(n / 1e3) + " kB";
  const poll = async () => {
    try {
      const s = await (await fetch("/status.json", { cache: "no-store" })).json();
      if (!s.running) return location.reload();
      if (s.total > 0) {
        bar.value = (100 * s.done) / s.total;
        document.getElementById("amount").textContent = size(s.done) + " of " + size(s.total);
      } else {
        bar.removeAttribute("value");
        document.getElementById("amount").textContent = "";
      }
      document.getElementById("log").replaceChildren(...(s.log || []).map((line) => {
        const li = document.createElement("li");
        li.textContent = line;
        return li;
      }));
    } catch {
      document.getElementById("amount").textContent = "ReadyShelf is not answering. Is it still running?";
    }
    setTimeout(poll, 1000);
  };
  poll();
}
