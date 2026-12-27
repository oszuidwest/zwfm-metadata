const previousStats = {};

// The card and its data for every name that was shown, per container.
const renderedCards = {
    'inputs-grid': new Map(),
    'outputs-grid': new Map(),
};

let ws = null;
let reconnectDelay = 1000;
const maxReconnectDelay = 30000;

// The server sends something at least every 10 seconds, so a longer silence means
// a dead connection. The browser itself can take minutes to report that.
let silenceTimer = null;
const silenceTimeout = 25000;

function el(tag, className = '', textContent = '') {
    const element = document.createElement(tag);
    return Object.assign(element, { className, textContent });
}

function createBadge(text, classes) {
    return el('span', `badge ${classes}`, text);
}

function createMetadataCard({ name, type }, hasChanged) {
    const card = el('div', 'card');
    if (hasChanged) {
        animateCardChange(card);
    }

    const header = el('div', 'card-header');
    header.append(el('h3', '', name), createBadge(type, 'badge-type'));

    const body = el('div', 'card-body');

    card.append(header, body);
    return { card, body };
}

const STATUS_CONFIG = {
    available: { color: 'text-success', label: 'Available' },
    expired: { color: 'text-warning', label: 'Expired' },
    unavailable: { color: 'text-danger', label: 'Unavailable' },
};

function establishWebSocketConnection() {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/ws/dashboard`;

    updateConnectionStatus('Connecting');
    ws = new WebSocket(wsUrl);
    restartSilenceTimer();

    ws.onopen = () => {
        // After a slow handshake, the first message still gets the full timeout.
        restartSilenceTimer();
        reconnectDelay = 1000;
        updateConnectionStatus('Connected');
    };

    ws.onmessage = (event) => {
        restartSilenceTimer();
        processDashboardUpdate(JSON.parse(event.data));
    };

    ws.onclose = handleDisconnect;
}

function restartSilenceTimer() {
    clearTimeout(silenceTimer);
    silenceTimer = setTimeout(() => {
        // On a dead connection the close event comes much later, so do not wait for it.
        ws.onclose = null;
        ws.close();
        handleDisconnect();
    }, silenceTimeout);
}

function handleDisconnect() {
    clearTimeout(silenceTimer);
    updateConnectionStatus('Disconnected');

    setTimeout(() => {
        establishWebSocketConnection();
        reconnectDelay = Math.min(reconnectDelay * 2, maxReconnectDelay);
    }, reconnectDelay);
}

function updateConnectionStatus(status) {
    const plugIcon = document.getElementById('plug-icon');
    const statusText = document.getElementById('connection-status');
    const connecting = status === 'Connecting';

    statusText.textContent = status;
    plugIcon.classList.toggle('animate-pulse', connecting);
    statusText.classList.toggle('animate-pulse', connecting);
}

function formatDisplayTime(timestamp, useRelative) {
    if (!timestamp) {
        return 'N/A';
    }

    const date = new Date(timestamp);
    const now = new Date();
    const diffSeconds = Math.floor((now - date) / 1000);

    if (useRelative && diffSeconds < 60) {
        if (diffSeconds < 5) {
            return 'just now';
        }
        return `${diffSeconds}s ago`;
    }

    return date.toLocaleTimeString();
}

// Refresh relative times locally because the server pushes only state changes.
function refreshRelativeTimes() {
    for (const element of document.querySelectorAll('[data-timestamp]')) {
        element.textContent = formatDisplayTime(
            element.dataset.timestamp,
            true,
        );
    }
}

function animateCardChange(element) {
    element.classList.add('animate-flash');
    setTimeout(() => {
        element.classList.remove('animate-flash');
    }, 500);
}

function updateStatistics(data) {
    const stats = {
        'total-inputs': data.inputs.length,
        'available-inputs': data.inputs.filter((i) => i.status === 'available')
            .length,
        'total-outputs': data.outputs.length,
        'active-flows': data.outputs.filter((o) => o.currentInput).length,
    };

    for (const [id, newValue] of Object.entries(stats)) {
        const element = document.getElementById(id);
        const oldValue = previousStats[id];

        element.textContent = newValue;

        if (oldValue !== undefined && oldValue !== newValue) {
            animateCardChange(element.parentElement);
        }

        previousStats[id] = newValue;
    }
}

function appendFieldBox(
    parent,
    className,
    fields,
    labelClass = 'text-muted-dark',
    valueClass = 'font-semibold',
) {
    const present = Object.entries(fields).filter(([, value]) => value);
    if (!present.length) {
        return;
    }

    const box = el('div', className);
    for (const [label, value] of present) {
        const row = el('div', 'mb-2');
        row.append(
            el('span', labelClass, `${label}: `),
            el('span', valueClass, value),
        );
        box.appendChild(row);
    }
    parent.appendChild(box);
}

function appendBadgeSection(parent, label, items, badgeClass, margin = 'mt-4') {
    if (!items?.length) {
        return;
    }

    const badges = el('div', 'badges');
    badges.append(...items.map((item) => createBadge(item, badgeClass)));
    parent.append(el('div', `section-label ${margin}`, label), badges);
}

function buildInputTimestampBox(input) {
    const container = el('div', 'text-muted text-sm card-divider');
    const isAvailable = input.status === 'available';
    const updatedTime = formatDisplayTime(input.updatedAt, isAvailable);

    const timeSpan = el('span', isAvailable ? 'font-medium' : '', updatedTime);
    if (isAvailable && input.updatedAt) {
        timeSpan.dataset.timestamp = input.updatedAt;
    }
    container.append('Updated: ', timeSpan);

    if (input.expiresAt) {
        container.appendChild(
            el('div', '', `Expires: ${formatDisplayTime(input.expiresAt)}`),
        );
    }

    return container;
}

function buildInputCard(input, prevInput) {
    const { card, body } = createMetadataCard(
        input,
        input.status !== prevInput?.status ||
            JSON.stringify(input.metadata) !==
                JSON.stringify(prevInput?.metadata),
    );

    const status = STATUS_CONFIG[input.status] || STATUS_CONFIG.unavailable;
    body.appendChild(el('div', `status ${status.color}`, status.label));
    appendFieldBox(
        body,
        'mt-3 text-sm',
        { Prefix: input.prefix, Suffix: input.suffix },
        'text-muted',
        'font-mono',
    );
    appendBadgeSection(body, 'Filters', input.filters, 'badge-brand', 'mt-3');
    appendFieldBox(
        body,
        'content-box-bordered mt-4 font-mono text-sm break-all',
        {
            Artist: input.metadata?.artist,
            Title: input.metadata?.title,
            'Song ID': input.metadata?.songID,
            Duration: input.metadata?.duration,
        },
    );
    body.appendChild(buildInputTimestampBox(input));

    return card;
}

// Rebuilds only the cards whose data changed. The others keep their layout and
// any text selected in them.
function updateCards(containerId, items, buildCard) {
    const rendered = renderedCards[containerId];
    const cards = items.map((item) => {
        const json = JSON.stringify(item);
        const old = rendered.get(item.name);
        if (old?.json === json) {
            return old.card;
        }
        const card = buildCard(item, old?.item);
        old?.card.replaceWith(card);
        rendered.set(item.name, { item, json, card });
        return card;
    });

    // Refilling detaches every card, so only do it when the list itself changed:
    // on the first message and after a restart with another config.
    const container = document.getElementById(containerId);
    const shown = container.children;
    if (
        shown.length !== cards.length ||
        cards.some((card, i) => card !== shown[i])
    ) {
        container.replaceChildren(...cards);
    }
}

function buildStatColumn(label, value, valueClass = '') {
    const col = el('div');
    col.appendChild(el('div', 'text-muted-dark text-sm', label));
    col.appendChild(el('div', `output-value ${valueClass}`, value));
    return col;
}

function buildOutputCard(output, prevOutput) {
    const { card, body } = createMetadataCard(
        output,
        !prevOutput || output.currentInput !== prevOutput.currentInput,
    );

    const statsBox = el('div', 'content-box');
    const inputValueClass = output.currentInput ? 'text-success' : 'text-faint';
    const timingStats = el('div', 'output-stats card-divider');
    timingStats.append(
        buildStatColumn('Delay', `${output.delay}s`),
        buildStatColumn(
            'Fallback',
            `${output.fallbackDelay > 0 ? '+' : ''}${output.fallbackDelay}s`,
        ),
    );
    statsBox.append(
        buildStatColumn(
            'Current Input',
            output.currentInput || 'None',
            inputValueClass,
        ),
        timingStats,
    );
    body.appendChild(statsBox);

    appendBadgeSection(
        body,
        'Inputs (priority order)',
        output.inputs,
        'badge-input',
    );
    appendBadgeSection(body, 'Formatters', output.formatters, 'badge-brand');

    return card;
}

function processDashboardUpdate(data) {
    if (!data || data.type === 'heartbeat') {
        return;
    }

    updateStatistics(data);
    updateCards('inputs-grid', data.inputs, buildInputCard);
    updateCards('outputs-grid', data.outputs, buildOutputCard);
}

establishWebSocketConnection();
setInterval(refreshRelativeTimes, 1000);
