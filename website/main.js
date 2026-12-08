const menu = document.querySelector("#menu");
menu.addEventListener("click", (e) => {
  if (e.target.closest("a")) menu.open = false;
});

const compare = document.querySelector("#compare");
compare.addEventListener("input", (e) => compare.style.setProperty("--pos", `${e.target.value}%`));
