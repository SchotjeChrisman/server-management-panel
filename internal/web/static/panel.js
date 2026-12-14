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

// A dialog the server sends open asks its question at once. Opened again with showModal it
// keeps the page behind it out of reach, as a dialog opened by a button does.
for (const dialog of document.querySelectorAll('dialog[open][data-modal]')) {
  dialog.close();
  dialog.showModal();
}
