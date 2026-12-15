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

// A Copy button puts the text of the element it names on the clipboard. Without script the
// text can still be selected.
document.addEventListener('click', (event) => {
  const button = event.target.closest('button[data-copy]');
  if (button) {
    navigator.clipboard.writeText(document.getElementById(button.dataset.copy).textContent);
  }
});

// A dialog the server sends open asks its question at once. Opened again with showModal it
// keeps the page behind it out of reach, as a dialog opened by a button does.
for (const dialog of document.querySelectorAll('dialog[open][data-modal]')) {
  dialog.close();
  dialog.showModal();
}

// Upload files lists the files chosen in its file field, each with its size and "Remove", and
// marks a file over the limit before anything is sent. Without script the field alone works.
const sizeUnits = ['KB', 'MB', 'GB'];
const unitStep = 1024;

// sizeText writes a size as the file manager does: "405 B", "3.4 KB", "212 KB", "10 MB".
function sizeText(bytes) {
  if (bytes < unitStep) {
    return `${bytes} B`;
  }
  let number = bytes / unitStep;
  let unit = 0;
  while (unit < sizeUnits.length - 1 && Math.round(number) >= unitStep) {
    number /= unitStep;
    unit += 1;
  }
  const shown = number >= 10 ? Math.round(number).toString() : number.toFixed(1).replace(/\.0$/, '');
  return `${shown} ${sizeUnits[unit]}`;
}

function textElement(tag, className, text) {
  const element = document.createElement(tag);
  element.className = className;
  element.textContent = text;
  return element;
}

// withoutFile takes one chosen file out of the field: a FileList cannot be changed, so the field
// gets a new one with the others.
function withoutFile(field, removed) {
  const kept = new DataTransfer();
  for (const file of field.files) {
    if (file !== removed) {
      kept.items.add(file);
    }
  }
  field.files = kept.files;
  field.dispatchEvent(new Event('change', { bubbles: true }));
}

function chosenFileLine(field, file) {
  const line = document.createElement('li');
  line.className = 'panel-chosen-file';
  const icon = document.createElement('i');
  icon.className = 'fas fa-file panel-cell-icon';
  icon.setAttribute('aria-hidden', 'true');
  line.append(icon, textElement('span', 'panel-chosen-file__name', file.name));
  if (file.size > Number(field.dataset.maxBytes)) {
    line.append(textElement('span', 'panel-chosen-file__too-large', `larger than ${field.dataset.maxText}`));
  }
  line.append(textElement('span', 'panel-chosen-file__size', sizeText(file.size)));
  const remove = textElement('button', 'pf-v6-c-button pf-m-link pf-m-inline', 'Remove');
  remove.type = 'button';
  remove.addEventListener('click', () => withoutFile(field, file));
  line.append(remove);
  return line;
}

for (const field of document.querySelectorAll('input[type="file"][data-chosen-files]')) {
  const list = document.getElementById(field.dataset.chosenFiles);
  field.addEventListener('change', () => {
    list.replaceChildren(...Array.from(field.files, (file) => chosenFileLine(field, file)));
  });
}

// A page marked to follow the server is loaded again every 5 seconds, but not while a dialog or a
// row menu is open under somebody's hand: that waits for the next 5 seconds. The notice of the
// last action is not shown again. Without script the page stands still.
const followSeconds = 5;

if (document.querySelector('[data-follow]')) {
  setInterval(() => {
    if (document.querySelector(':modal, :popover-open')) {
      return;
    }
    const address = new URL(window.location.href);
    address.searchParams.delete('notice');
    window.location.replace(address);
  }, followSeconds * 1000);
}

// Below PatternFly's xl width the sidebar is out of sight; the button in the top bar slides it in
// and out.
document.addEventListener('click', (event) => {
  const toggle = event.target.closest('[data-sidebar-toggle]');
  if (!toggle) {
    return;
  }
  const isExpanded = document.getElementById(toggle.getAttribute('aria-controls')).classList.toggle('pf-m-expanded');
  toggle.setAttribute('aria-expanded', String(isExpanded));
});

// "/" anywhere outside a field puts the cursor in the top bar's search box.
document.addEventListener('keydown', (event) => {
  const isTyping = event.target.closest('input, textarea, select, [contenteditable]');
  if (event.key !== '/' || isTyping || event.ctrlKey || event.metaKey || event.altKey) {
    return;
  }
  const search = document.querySelector('[data-search-shortcut]');
  if (search) {
    event.preventDefault();
    search.focus();
  }
});
