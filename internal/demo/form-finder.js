(() => {
  'use strict';
  const form = document.querySelector('#form-finder');
  if (!form) return;

  const prompt = form.elements.prompt;
  const button = form.querySelector('button');
  const status = form.querySelector('[role="status"]');
  const results = form.querySelector('ul');
  const cards = new Map([...document.querySelectorAll('a.tile[data-id]')].map(card => [card.dataset.id, card]));
  form.hidden = false;

  form.addEventListener('submit', async event => {
    event.preventDefault();
    const question = prompt.value.trim();
    if (!question || button.disabled) return;
    button.disabled = true;
    results.replaceChildren();
    status.textContent = form.dataset.searching;
    try {
      const response = await fetch(form.action, {
        method: 'POST',
        credentials: 'omit',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: question }),
      });
      if (response.status === 429) {
        status.textContent = form.dataset.busy;
        return;
      }
      if (!response.ok) throw new Error('form finder unavailable');
      const { packets } = await response.json();
      for (const code of packets) {
        const card = cards.get(code);
        if (!card) continue;
        const item = document.createElement('li');
        item.append(card.cloneNode(true));
        results.append(item);
      }
      status.textContent = results.childElementCount ? form.dataset.found : form.dataset.noMatch;
    } catch {
      status.textContent = form.dataset.unavailable;
    } finally {
      button.disabled = false;
    }
  });
})();
