import * as Sentry from "@sentry/browser";

// Injected at build time. Without a DSN nothing is sent.
const dsn = process.env.SENTRY_DSN;
if (dsn) Sentry.init({ dsn });

const menu = document.querySelector("#menu");
menu.addEventListener("click", (e) => {
  if (e.target.closest("a")) menu.open = false;
});

const compare = document.querySelector("#compare");
compare.addEventListener("input", (e) => compare.style.setProperty("--pos", `${e.target.value}%`));
