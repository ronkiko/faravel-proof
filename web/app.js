'use strict';
const $ = id => document.getElementById(id);
const BASE = '/proof';
const maxFileSize = 64 * 1024 * 1024;
const validDigest = /^0x[0-9a-f]{64}$/;
let mode = 'register', digest = '', target = '', epoch = 0, timer = null;
let ready = false, busy = false, remaining = 0, dailyLimit = 10, pollStarted = 0, lastProof = null;
$('share-url').hidden = true;

function message(text, kind = '') {
  $('message').textContent = text;
  $('message').className = `message ${kind}`;
}
function buttonState() {
  $('action').disabled = !ready || !digest || busy || !!target && digest !== target || mode === 'register' && remaining < 1 && lastProof?.status !== 'registered';
  $('action').textContent = busy ? 'Подождите…' : mode === 'verify' || lastProof?.status === 'registered' ? 'Проверить по блокчейну ↗' : 'Зарегистрировать отпечаток ↗';
}
function clearReceipt() {
  lastProof = null;
  $('proof-status').textContent = 'Ожидает файл';
  $('proof-description').textContent = 'Выберите файл, чтобы начать';
  $('status-box').className = 'status-box';
  for (const id of ['proof-time', 'proof-block', 'proof-tx', 'block-hash']) $(id).textContent = '—';
  $('share-panel').hidden = true;
  $('share-url').hidden = true;
  $('refresh').hidden = true;
}
function invalidate() {
  epoch++;
  clearTimeout(timer);
  busy = false;
  return epoch;
}
async function api(path, options) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 105000);
  try {
    const response = await fetch(path, { ...options, signal: controller.signal, cache: 'no-store', credentials: 'same-origin' });
    const body = await response.json();
    if (!response.ok) throw new Error(body.error || `Ошибка HTTP ${response.status}`);
    return body;
  } catch (error) {
    if (error.name === 'AbortError') throw new Error('Запрос прерван по времени. Проверьте состояние: повторная отправка не требуется.');
    throw error;
  } finally {
    clearTimeout(timeout);
  }
}
function shareLink(d) {
  return `${location.origin}${BASE}/p/${d}`;
}
function render(p) {
  lastProof = p;
  const states = {
    registered: ['Отпечаток зарегистрирован', 'Найден в контракте и каноническом блоке', 'registered'],
    absent: ['Запись не найдена', 'В этом контракте нет такого отпечатка', ''],
    pending: ['Транзакция отправлена', 'Ожидаем включения в блок. Обычно до 3 минут.', 'pending'],
    uncertain: ['Результат отправки неизвестен', 'Проверяем по хешу. Повторной отправки не будет.', 'uncertain'],
    reverted: ['Транзакция отклонена', 'Контракт не сохранил запись. Автоповтора нет.', 'error'],
    inconsistent: ['Данные требуют проверки', 'Receipt и состояние контракта не совпали.', 'error'],
  };
  const s = states[p.status] || ['Неизвестное состояние', 'Обновите состояние позже', 'error'];
  $('proof-status').textContent = s[0];
  $('proof-description').textContent = s[1];
  $('status-box').className = `status-box ${s[2]}`;
  $('proof-time').textContent = p.timestamp ? new Date(p.timestamp * 1000).toLocaleString('ru-RU', { timeZone: 'UTC' }) + ' UTC' : '—';
  $('proof-block').textContent = p.block ? `#${p.block.toLocaleString('ru-RU')}` : '—';
  $('proof-tx').textContent = p.txHash || '—';
  $('block-hash').textContent = p.blockHash || '—';
  $('contract').textContent = p.contract;
  $('share-panel').hidden = p.status !== 'registered';
  $('share-url').value = shareLink(p.digest);
  $('refresh').hidden = false;
  if (p.status === 'registered') {
    message(target && digest === target ? 'Файл совпадает с отпечатком в ссылке. Запись найдена в блокчейне.' : 'Готово. Отпечаток найден в блокчейне; ссылкой можно поделиться.', 'success');
  } else if (p.status === 'absent') {
    message(mode === 'verify' ? 'Отпечаток не зарегистрирован в этом контракте.' : remaining > 0 ? 'Отпечаток рассчитан. Можно зарегистрировать его в сети.' : 'Суточный лимит исчерпан. Проверка существующих доступна; новые регистрации — после 00:00 UTC.');
  } else {
    message(s[1], p.status === 'reverted' || p.status === 'inconsistent' ? 'error' : '');
  }
}
function schedule(d, currentEpoch) {
  if (!['pending', 'uncertain'].includes(lastProof?.status)) return;
  if (Date.now() - pollStarted > 5 * 60 * 1000) {
    message('Ожидание приостановлено через 5 минут. Транзакция всё ещё может быть включена. Используйте «Обновить состояние».');
    return;
  }
  timer = setTimeout(() => lookup(d, currentEpoch, true), 15000);
}
async function lookup(d, currentEpoch, poll = false) {
  try {
    await refreshBudget();
    const p = await api(`${BASE}/api/proofs/${d}`);
    if (currentEpoch !== epoch) return;
    render(p);
    schedule(d, currentEpoch);
  } catch (error) {
    if (currentEpoch !== epoch) return;
    message(`Проверка недоступна: ${error.message}`, 'error');
    $('proof-status').textContent = 'Не удалось проверить';
    $('proof-description').textContent = 'Это не означает, что запись отсутствует';
    $('status-box').className = 'status-box error';
    $('share-panel').hidden = true;
    $('refresh').hidden = false;
    if (poll && Date.now() - pollStarted < 5 * 60 * 1000) timer = setTimeout(() => lookup(d, currentEpoch, true), 30000);
  } finally {
    if (currentEpoch === epoch) { busy = false; buttonState(); }
  }
}
async function selectFile(file) {
  if (!file) return;
  const currentEpoch = invalidate();
  digest = '';
  clearReceipt();
  $('hash-panel').hidden = true;
  $('reset').hidden = false;
  $('file-title').textContent = file.name;
  $('file-subtitle').textContent = `${(file.size / 1024 / 1024).toFixed(2)} МБ · файл остаётся на устройстве`;
  if (file.size > maxFileSize) {
    message('Файл больше 64 МБ. Выберите файл меньшего размера.', 'error');
    buttonState(); return;
  }
  if (!globalThis.crypto?.subtle) {
    message('Web Crypto недоступен. Откройте приложение на localhost или через HTTPS.', 'error');
    buttonState(); return;
  }
  busy = true;
  message('Вычисляем SHA-256 в браузере…');
  buttonState();
  try {
    const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
    if (currentEpoch !== epoch) return;
    digest = '0x' + Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('');
    $('digest').textContent = digest.slice(2);
    $('hash-panel').hidden = false;
    if (target && target !== digest) {
      $('proof-status').textContent = 'Файл не совпадает';
      $('proof-description').textContent = 'SHA-256 отличается от отпечатка в ссылке';
      $('status-box').className = 'status-box error';
      message('Это другой файл. Его отпечаток не совпадает с доказательством по ссылке.', 'error');
      return;
    }
    pollStarted = Date.now();
    await lookup(digest, currentEpoch);
  } catch (error) {
    if (currentEpoch === epoch) message(`Не удалось прочитать файл: ${error.message}`, 'error');
  } finally {
    if (currentEpoch === epoch) { busy = false; buttonState(); }
  }
}
function setMode(next, keepTarget = false) {
  invalidate();
  mode = next;
  if (!keepTarget) {
    target = '';
    history.replaceState(null, '', BASE + '/');
    $('proof-context').hidden = true;
  }
  for (const tab of ['register', 'verify']) {
    $(tab + '-tab').classList.toggle('active', mode === tab);
    $(tab + '-tab').setAttribute('aria-selected', String(mode === tab));
    $(tab + '-tab').tabIndex = mode === tab ? 0 : -1;
  }
  $('work-panel').setAttribute('aria-labelledby', mode + '-tab');
  $('work-heading').textContent = mode === 'verify' ? 'Проверьте оригинальный файл' : 'Выберите файл';
  $('work-caption').textContent = mode === 'verify' ? 'Вычислим SHA-256 и найдём запись в контракте.' : 'Любой формат. Содержимое останется только у вас.';
  buttonState();
  if (digest && !target) { busy = true; pollStarted = Date.now(); lookup(digest, epoch); }
}
$('register-tab').addEventListener('click', () => setMode('register'));
$('verify-tab').addEventListener('click', () => setMode('verify'));
for (const id of ['register-tab', 'verify-tab']) $(id).addEventListener('keydown', event => {
  if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
    event.preventDefault();
    const next = event.key === 'Home' ? 'register' : event.key === 'End' ? 'verify' : mode === 'register' ? 'verify' : 'register';
    setMode(next); $(next + '-tab').focus();
  }
});
$('file').addEventListener('change', event => selectFile(event.target.files[0]));
for (const eventName of ['dragover', 'dragenter']) $('dropzone').addEventListener(eventName, event => { event.preventDefault(); $('dropzone').classList.add('dragover'); });
for (const eventName of ['dragleave', 'drop']) $('dropzone').addEventListener(eventName, event => { event.preventDefault(); $('dropzone').classList.remove('dragover'); });
$('dropzone').addEventListener('drop', event => selectFile(event.dataTransfer.files[0]));
window.addEventListener('dragover', event => event.preventDefault());
window.addEventListener('drop', event => event.preventDefault());
$('reset').addEventListener('click', () => {
  invalidate(); digest = ''; $('file').value = '';
  $('file-title').textContent = 'Перетащите файл сюда';
  $('file-subtitle').textContent = 'или выберите на устройстве';
  $('hash-panel').hidden = true; $('reset').hidden = true;
  clearReceipt(); message('Выберите файл. Его содержимое не отправляется на сервер.'); buttonState();
});
$('action').addEventListener('click', async () => {
  if (busy || !ready || !digest || target && digest !== target) return;
  const d = digest, currentEpoch = invalidate();
  busy = true; pollStarted = Date.now(); buttonState();
  if (mode === 'verify' || lastProof?.status === 'registered') { await lookup(d, currentEpoch); return; }
  message('Backend подписывает и отправляет транзакцию. Файл не передаётся…');
  try {
    const p = await api(`${BASE}/api/proofs/${d}`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Proof-Request': '1' }, body: '{}' });
    await refreshBudget().catch(() => { remaining = Math.max(0, remaining - 1); });
    if (currentEpoch !== epoch) return;
    render(p); schedule(d, currentEpoch);
  } catch (error) {
    if (currentEpoch === epoch) {
      message(error.message, 'error');
      $('proof-status').textContent = 'Нужно проверить состояние';
      $('proof-description').textContent = 'Не считайте ошибку гарантией отсутствия транзакции';
      $('refresh').hidden = false;
    }
  } finally {
    if (currentEpoch === epoch) { busy = false; buttonState(); }
  }
});
$('refresh').addEventListener('click', () => {
  const d = target || digest;
  if (!d || busy) return;
  const currentEpoch = invalidate(); busy = true; pollStarted = Date.now(); buttonState();
  lookup(d, currentEpoch);
});
$('copy-hash').addEventListener('click', async () => {
  try { await navigator.clipboard.writeText(digest.slice(2)); message('SHA-256 скопирован.'); }
  catch { message('Выделите отпечаток и скопируйте вручную.'); }
});
$('share').addEventListener('click', async () => {
  const link = shareLink(lastProof.digest);
  $('share-url').value = link; $('share-url').hidden = false;
  try { await navigator.clipboard.writeText(link); message('Ссылка скопирована. Для проверки получателю также нужен оригинальный файл.', 'success'); }
  catch { $('share-url').focus(); $('share-url').select(); message('Скопируйте выделенную ссылку.'); }
});
window.addEventListener('pagehide', () => clearTimeout(timer));

async function refreshBudget() {
  const c = await api(BASE + '/api/config');
  remaining = c.remaining;
  dailyLimit = c.dailyLimit;
  $('budget-note').textContent = `Общий лимит: ${dailyLimit} новых регистраций за UTC-сутки. Осталось: ${remaining}. Обновление в 00:00 UTC. Проверка существующих доказательств этот лимит не расходует.`;
  return c;
}

(async function boot() {
  try {
    const c = await refreshBudget();
    $('contract').textContent = c.contract;
    $('wallet').textContent = c.wallet;
    ready = true;
    message(remaining ? `Готово к работе. Сегодня доступно новых регистраций: ${remaining}.` : 'Суточный лимит исчерпан. Проверка существующих доказательств доступна.');
    if (location.pathname.startsWith(BASE + '/p/')) {
      const d = location.pathname.slice((BASE + '/p/').length).toLowerCase();
      if (!validDigest.test(d)) throw new Error('Некорректная ссылка на доказательство');
      target = d;
      setMode('verify', true);
      $('proof-context').hidden = false;
      $('target-digest').textContent = d;
      busy = true; pollStarted = Date.now();
      await lookup(d, epoch);
      if (lastProof?.status === 'registered') message('Запись по ссылке найдена. Выберите файл, чтобы проверить совпадение.');
    }
  } catch (error) {
    message(`Приложение недоступно: ${error.message}`, 'error');
  } finally { buttonState(); }
})();
