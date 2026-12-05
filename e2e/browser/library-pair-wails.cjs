async function selectWailsView(page, view, waitFor) {
  const label = view === "grid" ? "Grid view" : "List view";
  const other = view === "grid" ? "List view" : "Grid view";
  const button = page.getByRole("button", { name: label, exact: true });
  const otherButton = page.getByRole("button", { name: other, exact: true });
  await button.click();
  await waitFor(async () => {
    const [selected, otherSelected, regions, tables] = await Promise.all([
      button.getAttribute("aria-pressed"),
      otherButton.getAttribute("aria-pressed"),
      page.getByRole("region", { name: label, exact: true }).count(),
      page.locator("table").count(),
    ]);
    return (
      selected === "true" &&
      otherSelected === "false" &&
      regions === 1 &&
      tables === (view === "list" ? 1 : 0)
    );
  }, `Wails ${view} view`);
}

module.exports = { selectWailsView };
