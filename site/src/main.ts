import { all, find, replay } from "./find.ts";
import { hero } from "./hero.ts";

function story(): void {
  const stage = find(".stage");
  const steps = all(".steps li");
  const near = new IntersectionObserver(
    (entries) => {
      for (const { isIntersecting, target } of entries) {
        if (!isIntersecting) continue;
        for (const step of steps) step.classList.toggle("now", step === target);
        stage.dataset.step = (target as HTMLElement).dataset.step;
      }
    },
    {
      rootMargin: matchMedia("(width >= 64rem)").matches
        ? "-50% 0px -50% 0px"
        : "-72% 0px -28% 0px",
    },
  );
  for (const step of steps) near.observe(step);
  steps[0]?.classList.add("now");

  stage.dataset.far = "";
  const arrives = new IntersectionObserver(
    ([entry]) => {
      if (!entry?.isIntersecting) return;
      delete stage.dataset.far;
      arrives.disconnect();
    },
    { threshold: 0.45 },
  );
  arrives.observe(stage);
  find("[data-approve]").addEventListener("click", () => {
    steps[5]?.scrollIntoView({ block: "center" });
  });
}

/** What the page shows once it comes into view. */
function arrivals(): void {
  const near = new IntersectionObserver(
    (entries) => {
      for (const { isIntersecting, target } of entries) {
        if (!isIntersecting) continue;
        target.classList.add("in");
        near.unobserve(target);
      }
    },
    { threshold: 0.15, rootMargin: "0px 0px -8% 0px" },
  );
  for (const element of all("[data-in]")) near.observe(element);
  const end = find(".end");
  new IntersectionObserver(
    ([entry]) => {
      if (entry?.isIntersecting) end.classList.add("seen");
    },
    { threshold: 0.5 },
  ).observe(end);
  document.documentElement.classList.add("moves");
}

function attacks(): void {
  const panel = find(".finding");
  const link = find<HTMLAnchorElement>('[data-finding="link"]');
  const report = link.href;
  const cells = all<HTMLButtonElement>(".cell");
  const show = (cell: HTMLButtonElement) => {
    if (cell.getAttribute("aria-pressed") === "true") return;
    const [name = "", outcome = ""] = cell.ariaLabel?.split(", ") ?? [];
    for (const other of cells) {
      other.ariaPressed = String(other === cell);
      other.tabIndex = other === cell ? 0 : -1;
    }
    const state = find('[data-finding="outcome"]');
    state.textContent =
      { defended: "Defended", partly: "Partly defended" }[outcome] ?? "Not defended";
    state.toggleAttribute("data-open", outcome !== "defended");
    find('[data-finding="name"]').textContent = name;
    find('[data-finding="what"]').textContent = cell.dataset.what ?? "";
    find('[data-finding="did"]').textContent = cell.dataset.did ?? "";
    link.href = `${report}#${name}`;
    replay(panel, "change");
  };
  for (const [index, cell] of cells.entries()) {
    cell.addEventListener("click", () => show(cell));
    cell.addEventListener("pointerenter", (event) => {
      if (event.pointerType === "mouse") show(cell);
    });
    cell.addEventListener("keydown", (event) => {
      const by = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
      const next = by && cells[(index + by + cells.length) % cells.length];
      if (!next) return;
      event.preventDefault();
      next.focus();
      show(next);
    });
  }
  const open = cells.find((cell) => cell.dataset.outcome === "not defended");
  if (open) show(open);
  panel.classList.remove("change");
}

function tabs(list: HTMLElement): void {
  const buttons = all<HTMLButtonElement>('[role="tab"]', list);
  const choose = (chosen: HTMLButtonElement) => {
    for (const button of buttons) {
      const on = button === chosen;
      button.ariaSelected = String(on);
      button.tabIndex = on ? 0 : -1;
      find(`#${button.getAttribute("aria-controls")}`).hidden = !on;
    }
  };
  for (const [index, button] of buttons.entries()) {
    button.addEventListener("click", () => choose(button));
    button.addEventListener("keydown", (event) => {
      const by = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
      const next = by && buttons[(index + by + buttons.length) % buttons.length];
      if (!next) return;
      event.preventDefault();
      next.focus();
      choose(next);
    });
  }
  if (buttons[0]) choose(buttons[0]);
}

function copies(): void {
  for (const button of all<HTMLButtonElement>("[data-copy]")) {
    const label = find("span", button);
    button.addEventListener("click", async () => {
      const text = find(`#${button.dataset.copy}`).textContent ?? "";
      const done = await navigator.clipboard.writeText(text).then(
        () => true,
        () => false,
      );
      label.textContent = done ? "Copied" : "Not copied";
      setTimeout(() => {
        label.textContent = "Copy";
      }, 1600);
    });
  }
}

function bar(): void {
  const top = find(".bar");
  const count = find(".count");
  const page = find(".page");
  const end = find(".end");
  const under = () => {
    const line = top.offsetHeight / 2;
    const person = !find("#person").hidden;
    const light = page.getBoundingClientRect().top < line && end.getBoundingClientRect().top > line;
    top.dataset.over = person && light ? "page" : "dark";
    const moved = person ? find(".hero").getBoundingClientRect().top < -8 : scrollY > 8;
    top.toggleAttribute("data-moved", moved && end.getBoundingClientRect().top > line);
    count.hidden = !(person && light && count.dataset.waiting !== "0");
  };
  addEventListener("scroll", under, { passive: true });
  addEventListener("resize", under);

  const read = (as: string) => {
    const agent = as === "agent";
    find("#person").hidden = agent;
    find("#agent").hidden = !agent;
    for (const button of all("[data-view]", top)) {
      button.ariaPressed = String(button.dataset.view === as);
    }
    under();
  };
  for (const button of all("[data-view]", top)) {
    button.addEventListener("click", () => {
      const as = button.dataset.view ?? "person";
      const address = new URL(location.href);
      if (as === "agent") address.searchParams.set("view", as);
      else address.searchParams.delete("view");
      history.replaceState(null, "", address);
      const change = () => {
        read(as);
        scrollTo({ top: 0, behavior: "instant" });
      };
      if (document.startViewTransition) document.startViewTransition(change);
      else change();
    });
  }
  read(new URLSearchParams(location.search).get("view") === "agent" ? "agent" : "person");
}

for (const list of all('[role="tablist"]')) tabs(list);
if (new URLSearchParams(location.search).has("share")) {
  document.documentElement.classList.add("share");
}
arrivals();
copies();
attacks();
story();
hero();
bar();
