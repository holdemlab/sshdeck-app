import { html } from './html.js';

// Outline icons on a 24 px grid.
const PATHS = {
  chevron: 'M9 6l6 6-6 6',
  folder: 'M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2z',
  server: 'M5 4h14a1 1 0 011 1v5a1 1 0 01-1 1H5a1 1 0 01-1-1V5a1 1 0 011-1zM5 13h14a1 1 0 011 1v5a1 1 0 01-1 1H5a1 1 0 01-1-1v-5a1 1 0 011-1zM8 7.5h.01M8 16.5h.01',
  terminal: 'M5 7l5 5-5 5M12 18h7',
  plus: 'M12 5v14M5 12h14',
  search: 'M11 4a7 7 0 100 14 7 7 0 000-14zM20 20l-4-4',
  key: 'M8 10a5 5 0 100 10 5 5 0 000-10zM11.5 11.5L20 3M16 7l3 3M13.5 9.5l2 2',
  settings: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5',
  menu: 'M4 6h16M4 12h16M4 18h16',
  sidebar: 'M4 5h16v14H4zM9 5v14',
  more: 'M12 5.5h.01M12 12h.01M12 18.5h.01',
  close: 'M6 6l12 12M18 6L6 18',
  tunnel: 'M4 8h14M15 5l3 3-3 3M20 16H6M9 13l-3 3 3 3',
  power: 'M12 3v9M7 6.5a8 8 0 1010 0',
  refresh: 'M20 11a8 8 0 10-2.3 6M20 5v6h-6',
  copy: 'M9 9h10a1 1 0 011 1v9a1 1 0 01-1 1H9a1 1 0 01-1-1v-9a1 1 0 011-1zM5 15H4V5a1 1 0 011-1h10v1',
  info: 'M12 3a9 9 0 100 18 9 9 0 000-18zM12 11v6M12 7.5h.01',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5',
  edit: 'M4 20h4L19 9a2.8 2.8 0 00-4-4L4 16zM13.5 6.5l4 4',
  import: 'M12 3v12M8 11l4 4 4-4M4 17v3h16v-3',
  upload: 'M12 16V4M8 8l4-4 4 4M5 20h14',
  paste: 'M9 4h6v3H9zM8 5H5v15h14V5h-3',
  warning: 'M12 4l9 16H3zM12 10v4M12 17h.01',
  check: 'M5 12l5 5L20 7',
  cut: 'M6 9a3 3 0 100-6 3 3 0 000 6zM6 21a3 3 0 100-6 3 3 0 000 6zM8.1 8.1L20 20M8.1 15.9L20 4',
  up: 'M6 15l6-6 6 6',
  down: 'M6 9l6 6 6-6',
  palette: 'M12 3a9 9 0 000 18c1.4 0 2-.9 2-1.8 0-1.4-1.3-1.7-1.3-3 0-1 .8-1.7 1.8-1.7H17a4 4 0 004-4c0-4.3-4-7.5-9-7.5zM7.5 11h.01M10 7.5h.01M14.5 7.5h.01',
  keyboard: 'M4 6h16a1 1 0 011 1v10a1 1 0 01-1 1H4a1 1 0 01-1-1V7a1 1 0 011-1zM7 10h.01M10.5 10h.01M14 10h.01M17 10h.01M8 14h8',
  shield: 'M12 3l8 3v5c0 5-3.4 8.5-8 10-4.6-1.5-8-5-8-10V6z',
  list: 'M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01',
  gear: 'M12 9a3 3 0 100 6 3 3 0 000-6zM10.5 3h3l.5 2.5 1.5.9 2.4-.9 1.5 2.6-1.9 1.7v1.8l1.9 1.7-1.5 2.6-2.4-.8-1.5.8-.5 2.6h-3l-.5-2.6-1.5-.8-2.4.8-1.5-2.6 1.9-1.7v-1.8L4.6 8.1l1.5-2.6 2.4.9 1.5-.9z',
};

export function Icon({ name, size = 18 }) {
  return html`<svg class="icon" width=${size} height=${size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
    stroke-width=${name === 'more' ? 3 : 1.75} stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d=${PATHS[name]} />
  </svg>`;
}
