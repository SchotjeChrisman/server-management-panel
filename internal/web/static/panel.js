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

// The top bar's search box shows what it finds while it is typed in: a few results of each kind
// and a link to all of them. Down and Up walk through the results, Escape closes them. Without
// script Enter opens the search page.
const liveSearchDelay = 150;
const liveShownPerSection = 5;

function liveSearchItem(name, path, where) {
  const item = document.createElement('li');
  item.className = 'pf-v6-c-menu__list-item';
  item.setAttribute('role', 'none');
  const link = document.createElement('a');
  link.className = 'pf-v6-c-menu__item';
  link.href = path;
  link.setAttribute('role', 'option');
  const main = document.createElement('span');
  main.className = 'pf-v6-c-menu__item-main';
  main.append(textElement('span', 'pf-v6-c-menu__item-text', name));
  link.append(main);
  if (where) {
    link.append(textElement('span', 'pf-v6-c-menu__item-description', where));
  }
  item.append(link);
  return item;
}

function liveSearchGroup(title, items) {
  const group = document.createElement('section');
  group.className = 'pf-v6-c-menu__group';
  group.setAttribute('role', 'group');
  const list = document.createElement('ul');
  list.className = 'pf-v6-c-menu__list';
  list.setAttribute('role', 'none');
  list.append(...items);
  if (title) {
    group.setAttribute('aria-label', title);
    group.append(textElement('h2', 'pf-v6-c-menu__group-title', title));
  }
  group.append(list);
  return group;
}

function liveSearchGroups(results, allResultsPath) {
  const groups = (results.Sections ?? []).map((section) => {
    const items = section.Found.slice(0, liveShownPerSection).map((found) => liveSearchItem(found.Name, found.Path, found.Where));
    return liveSearchGroup(section.Title, items);
  });
  const allText = groups.length ? `All results for “${results.Query}”` : `Nothing has “${results.Query}” in its name`;
  groups.push(liveSearchGroup('', [liveSearchItem(allText, allResultsPath, '')]));
  return groups;
}

for (const box of document.querySelectorAll('[data-live-search]')) {
  const form = box.querySelector('form');
  const field = form.querySelector('input[name="q"]');
  const menu = box.querySelector('.panel-live-search');
  const content = menu.querySelector('.pf-v6-c-menu__content');
  content.id = `${menu.id}-list`;
  field.setAttribute('role', 'combobox');
  field.setAttribute('aria-autocomplete', 'list');
  field.setAttribute('aria-expanded', 'false');
  field.setAttribute('aria-controls', content.id);
  let waiting;
  let asked;

  const show = (isShown) => {
    menu.hidden = !isShown;
    field.setAttribute('aria-expanded', String(isShown));
  };

  const search = async () => {
    asked?.abort();
    if (field.value.trim() === '') {
      show(false);
      return;
    }
    asked = new AbortController();
    const query = new URLSearchParams({ q: field.value });
    try {
      const answer = await fetch(`${box.dataset.liveSearch}?${query}`, { signal: asked.signal });
      // A session that ended answers with the sign-in page: Enter still opens the search page.
      if (!answer.ok || answer.headers.get('Content-Type') !== 'application/json') {
        show(false);
        return;
      }
      content.replaceChildren(...liveSearchGroups(await answer.json(), `${form.action}?${query}`));
      show(true);
    } catch (error) {
      if (error.name !== 'AbortError') {
        show(false);
        throw error;
      }
    }
  };

  field.addEventListener('input', () => {
    asked?.abort();
    clearTimeout(waiting);
    waiting = setTimeout(search, liveSearchDelay);
  });
  field.addEventListener('focus', () => {
    if (field.value.trim() !== '' && content.childElementCount) {
      show(true);
    }
  });
  // Safari and Firefox on macOS do not focus a link that is pressed, so the field would lose
  // focus to nothing and close the results before the click lands.
  menu.addEventListener('mousedown', (event) => event.preventDefault());
  box.addEventListener('focusout', (event) => {
    if (!box.contains(event.relatedTarget)) {
      show(false);
    }
  });
  box.addEventListener('keydown', (event) => {
    const options = Array.from(menu.querySelectorAll('[role="option"]'));
    const at = options.indexOf(document.activeElement);
    if (event.key === 'Escape') {
      show(false);
      field.focus();
    } else if (event.key === 'ArrowDown' && !menu.hidden) {
      event.preventDefault();
      options[Math.min(at + 1, options.length - 1)]?.focus();
    } else if (event.key === 'ArrowUp' && at >= 0) {
      event.preventDefault();
      (at === 0 ? field : options[at - 1]).focus();
    }
  });
}
