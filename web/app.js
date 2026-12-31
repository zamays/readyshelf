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

const size = (n) => n >= 1e12 ? (n / 1e12).toFixed(1) + " TB" : n >= 1e9 ? (n / 1e9).toFixed(1) + " GB" : n >= 1e6 ? (n / 1e6).toFixed(1) + " MB" : Math.round(n / 1e3) + " kB";

// "Select all" boxes tick every download inside their part of the page,
// including rows that a search is hiding. They have no name, so they are never
// sent with the form.
const selectAll = [...document.querySelectorAll("input[data-all]")];
if (selectAll.length) {
  const boxes = (all) => [...document.querySelector(all.dataset.all).querySelectorAll("input[name]:not(:disabled)")];
  const show = () => {
    for (const all of selectAll) {
      // The checklist box starts ticked and is not a download, so it does not
      // make "Select everything" look partly ticked.
      const list = boxes(all).filter((box) => box.name === "item");
      const ticked = list.filter((box) => box.checked).length;
      all.disabled = list.length === 0;
      all.checked = ticked > 0 && ticked === list.length;
      all.indeterminate = ticked > 0 && ticked < list.length;
    }
  };
  for (const all of selectAll) {
    all.closest(".selectall").hidden = false;
    all.addEventListener("change", () => {
      const list = boxes(all);
      // The checklist box is not a download from the list, so it is not counted.
      const items = list.filter((box) => box.name === "item");
      if (all.checked && items.filter((box) => !box.checked).length > 1) {
        const total = items.reduce((sum, box) => sum + Number(box.dataset.bytes), 0);
        const sure = confirm("Are you sure? This ticks " + items.length + " downloads, " + size(total) +
          " in all. That can take days and fill a drive, and many people need only a few of them." +
          "\n\nNothing is downloaded until you review and start.");
        if (!sure) return show(); // put the boxes back as they were
      }
      for (const box of list) box.checked = all.checked;
      show();
    });
  }
  document.getElementById("choices").addEventListener("change", show);
  // Going back to this page can bring the ticks back without a change event.
  addEventListener("pageshow", show);
  show();
}

// Dropping files anywhere on a page with a drop box puts them in its file
// input. Without this, a drop that misses the box opens the PDF and leaves.
const drop = document.querySelector(".drop");
if (drop) {
  const input = drop.querySelector("input[type=file]");
  const files = (e) => e.dataTransfer.types.includes("Files");
  let leaving;
  addEventListener("dragover", (e) => {
    if (!files(e)) return;
    e.preventDefault();
    drop.classList.add("over");
    // dragover repeats while files are over the page, and stops when they go.
    clearTimeout(leaving);
    leaving = setTimeout(() => drop.classList.remove("over"), 200);
  });
  addEventListener("drop", (e) => {
    if (!files(e)) return;
    e.preventDefault();
    drop.classList.remove("over");
    input.files = e.dataTransfer.files;
  });
}

const job = document.getElementById("job");
const say = (text) => {
  const spoken = document.getElementById("spoken");
  if (spoken.textContent !== text) spoken.textContent = text;
};
// A page that opens with the result in place is not read out, so repeat it.
if (job && job.dataset.running !== "true") setTimeout(() => say(document.getElementById("state").textContent), 500);
if (job && job.dataset.running === "true") {
  const bar = document.getElementById("bar");
  // Screen readers are told about each new step and each tenth of a download,
  // at most twice a minute. The amount on screen changes every second.
  let quietUntil = 0;
  const sayProgress = (s) => {
    if (Date.now() < quietUntil) return;
    quietUntil = Date.now() + 30000;
    const step = (s.log || []).at(-1) || "";
    say(s.total > 0 ? step + " " + Math.floor((10 * s.done) / s.total) * 10 + "%" : step);
  };
  const poll = async () => {
    try {
      const s = await (await fetch("/status.json", { cache: "no-store" })).json();
      if (!s.running) return location.reload();
      sayProgress(s);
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
      const lost = "ReadyShelf is not answering. Is it still running?";
      document.getElementById("amount").textContent = lost;
      say(lost);
    }
    setTimeout(poll, 1000);
  };
  poll();
}
