// What native HTML cannot do for the panel's pages.

// The tick box in a table's head ticks or unticks every row of that table.
document.addEventListener('change', (event) => {
  if (!event.target.matches('[data-tick-all]')) {
    return;
  }
  const rowTicks = event.target.closest('table').querySelectorAll('tbody input[type="checkbox"]');
  for (const rowTick of rowTicks) {
    rowTick.checked = event.target.checked;
  }
});

// Browsers from 2025 on open a dialog from <button command="show-modal" commandfor="id">
// on their own. Older ones need this.
if (!('command' in HTMLButtonElement.prototype)) {
  document.addEventListener('click', (event) => {
    const opener = event.target.closest('button[command="show-modal"]');
    if (opener) {
      document.getElementById(opener.getAttribute('commandfor')).showModal();
    }
  });
}

// "Delete" in the menu of a row asks the list's own question about that row alone: it ticks
// the row, unticks every other one and opens the dialog. Opening the dialog closes the menu.
document.addEventListener('click', (event) => {
  const entry = event.target.closest('[data-ticks-only]');
  if (!entry) {
    return;
  }
  const rowTicks = entry.closest('table').querySelectorAll('tbody input[type="checkbox"]');
  for (const rowTick of rowTicks) {
    rowTick.checked = rowTick.value === entry.dataset.ticksOnly;
  }
  document.getElementById(entry.dataset.opens).showModal();
});
