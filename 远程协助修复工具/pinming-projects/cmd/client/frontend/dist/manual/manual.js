'use strict';

const chapters = [...document.querySelectorAll('main section[id]')];
const links = [...document.querySelectorAll('.toc a')];
const search = document.getElementById('manual-search');
const status = document.getElementById('search-status');

function highlightChapter() {
  const active = location.hash || '#start';
  for (const link of links) {
    if (link.hash === active) link.setAttribute('aria-current', 'location');
    else link.removeAttribute('aria-current');
  }
}

function filterChapters() {
  const query = search.value.trim().toLowerCase();
  const terms = query.split(/\s+/).filter(Boolean);
  let count = 0;
  for (const chapter of chapters) {
    const text = chapter.textContent.toLowerCase();
    chapter.hidden = !terms.every(term => text.includes(term));
    if (!chapter.hidden) count++;
  }
  for (const link of links) {
    link.hidden = document.getElementById(link.hash.slice(1)).hidden;
  }
  status.hidden = !query;
  status.textContent = count ? `找到 ${count} 个相关章节` : '没有找到匹配的说明，请试试其它关键词。';
  return count;
}

search.addEventListener('input', filterChapters);
search.addEventListener('keydown', event => {
  if (event.key === 'Enter') {
    event.preventDefault();
    if (filterChapters()) {
      const first = chapters.find(chapter => !chapter.hidden);
      if (location.hash === '#' + first.id) first.scrollIntoView();
      else location.hash = first.id;
    }
  }
});

document.querySelector('main').addEventListener('click', event => {
  const link = event.target.closest('a[href^="#"]');
  if (!link) return;
  const target = document.getElementById(link.hash.slice(1));
  if (target?.hidden) {
    search.value = '';
    filterChapters();
  }
});

window.addEventListener('hashchange', highlightChapter);
highlightChapter();
const imageDialog = document.querySelector('.image-dialog');
const largeImage = imageDialog.querySelector('img');
for (const image of document.querySelectorAll('figure img')) {
  const trigger = document.createElement('button');
  trigger.className = 'image-button';
  trigger.type = 'button';
  trigger.setAttribute('aria-label', '放大截图：' + image.alt);
  image.replaceWith(trigger);
  trigger.append(image);
  trigger.addEventListener('click', () => {
    imageDialog.querySelector('strong').textContent = image.closest('figure').querySelector('figcaption').textContent;
    largeImage.src = image.src;
    largeImage.alt = image.alt;
    imageDialog.showModal();
  });
}

document.addEventListener('keydown', event => {
  if (event.key !== 'Escape' || imageDialog.open) return;
  const dialog = window.frameElement?.closest('dialog[open]');
  if (dialog) {
    event.preventDefault();
    dialog.close();
  }
});
