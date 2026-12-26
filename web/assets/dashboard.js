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

function el(tag, className, textContent) {
    const element = document.createElement(tag);
    if (className) {
        element.className = className;
    }
    if (textContent !== undefined) {
        element.textContent = textContent;
    }
    return element;
}

function createLabeledField(
    label,
    value,
    labelClass = 'text-muted-dark',
    valueClass = 'font-semibold',
) {
    const container = el('div', 'mb-2');
    const labelSpan = el('span', labelClass, `${label}: `);
    const valueSpan = el('span', valueClass, value);
    container.append(labelSpan, valueSpan);
    return container;
}

function createBadge(text, classes) {
    return el('span', `badge ${classes}`, text);
}

function createStatusBadge(status) {
    const config = STATUS_CONFIG[status] || STATUS_CONFIG.unavailable;
    const container = el('div', 'flex items-center mb-3');
    const dot = el('span', `status-dot ${config.dot}`);
    const label = el('span', `font-semibold ${config.text}`, config.label);
    container.append(dot, label);
    return container;
}

function createMetadataCard(name, type, headerClass, hasChanged) {
    const card = el('div', 'card');
    if (hasChanged) {
        animateCardChange(card);
    }

    const header = el('div', `card-header ${headerClass}`);
    const titleRow = el('div', 'card-title-row');
    const h3 = el('h3', null, name);
    const typeBadge = createBadge(type, TAG_CLASSES.type);
    titleRow.append(h3, typeBadge);
    header.appendChild(titleRow);

    const body = el('div', 'card-body');

    card.append(header, body);
    return { card, body };
}

const STATUS_CONFIG = {
    available: { dot: 'bg-success', text: 'text-success', label: 'Available' },
    expired: { dot: 'bg-warning', text: 'text-warning', label: 'Expired' },
    unavailable: {
        dot: 'bg-danger',
        text: 'text-danger',
        label: 'Unavailable',
    },
};

const CONNECTION_LABELS = {
    connected: 'Connected',
    disconnected: 'Disconnected',
    connecting: 'Connecting',
};

const TAG_CLASSES = {
    input: 'badge-input',
    formatter: 'badge-brand',
    filter: 'badge-brand',
    type: 'badge-type',
};

const CARD_HEADER_CLASSES = {
    input: 'card-header-brand',
    output: 'card-header-slate',
};

function hasDataChanged(current, previous, compareKeys) {
    if (!previous) {
        return true;
    }
    return compareKeys.some((key) => {
        if (typeof current[key] === 'object') {
            return (
                JSON.stringify(current[key]) !== JSON.stringify(previous[key])
            );
        }
        return current[key] !== previous[key];
    });
}

function establishWebSocketConnection() {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/ws/dashboard`;

    updateConnectionStatus('connecting');
    ws = new WebSocket(wsUrl);
    restartSilenceTimer();

    ws.onopen = () => {
        // After a slow handshake, the first message still gets the full timeout.
        restartSilenceTimer();
        reconnectDelay = 1000;
        updateConnectionStatus('connected');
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
    updateConnectionStatus('disconnected');

    setTimeout(() => {
        establishWebSocketConnection();
        reconnectDelay = Math.min(reconnectDelay * 2, maxReconnectDelay);
    }, reconnectDelay);
}

function updateConnectionStatus(status) {
    const plugIcon = document.getElementById('plug-icon');
    const statusText = document.getElementById('connection-status');
    const connecting = status === 'connecting';

    statusText.textContent = CONNECTION_LABELS[status] || 'Unknown';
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

function buildMetadataBox(metadata) {
    if (!metadata) {
        return null;
    }

    const metadataFields = [
        { key: 'artist', label: 'Artist' },
        { key: 'title', label: 'Title' },
        { key: 'songID', label: 'Song ID' },
        { key: 'duration', label: 'Duration' },
    ];

    const fields = metadataFields
        .filter((field) => metadata[field.key])
        .map((field) => createLabeledField(field.label, metadata[field.key]));

    if (fields.length === 0) {
        return null;
    }

    const container = el(
        'div',
        'content-box-bordered mt-4 font-mono text-sm break-all',
    );
    container.append(...fields);
    return container;
}

function buildPrefixSuffixBox(input) {
    const fields = [
        { label: 'Prefix', value: input.prefix },
        { label: 'Suffix', value: input.suffix },
    ].filter((f) => f.value);

    if (fields.length === 0) {
        return null;
    }

    const container = el('div', 'mt-3 space-y-1');
    for (const field of fields) {
        const wrapper = el('div', 'text-sm');
        wrapper.appendChild(
            createLabeledField(
                field.label,
                field.value,
                'text-muted',
                'font-mono',
            ),
        );
        container.appendChild(wrapper);
    }
    return container;
}

function buildBadgeSection(label, items, badgeClass) {
    if (!items || items.length === 0) {
        return null;
    }

    const container = el('div');
    container.appendChild(el('div', 'section-label', label));

    const badgeContainer = el('div', 'flex flex-wrap gap-2');
    for (const item of items) {
        badgeContainer.appendChild(createBadge(item, badgeClass));
    }
    container.appendChild(badgeContainer);

    return container;
}

function buildInputTimestampBox(input) {
    const container = el('div', 'text-muted text-sm mt-4 pt-4 border-t');
    const isAvailable = input.status === 'available';
    const updatedTime = formatDisplayTime(input.updatedAt, isAvailable);

    const updatedDiv = el('div');
    const labelSpan = el('span', null, 'Updated: ');
    const timeSpan = el('span', isAvailable ? 'font-medium' : '', updatedTime);
    if (isAvailable && input.updatedAt) {
        timeSpan.dataset.timestamp = input.updatedAt;
    }
    updatedDiv.append(labelSpan, timeSpan);
    container.appendChild(updatedDiv);

    if (input.expiresAt) {
        container.appendChild(
            el('div', null, `Expires: ${formatDisplayTime(input.expiresAt)}`),
        );
    }

    return container;
}

function appendIfPresent(parent, element) {
    if (element) {
        parent.appendChild(element);
    }
}

function buildInputCard(input, prevInput) {
    const hasChanged = hasDataChanged(input, prevInput, ['status', 'metadata']);

    const { card, body } = createMetadataCard(
        input.name,
        input.type,
        CARD_HEADER_CLASSES.input,
        hasChanged,
    );

    body.appendChild(createStatusBadge(input.status));
    appendIfPresent(body, buildPrefixSuffixBox(input));

    const filterSection = buildBadgeSection(
        'Filters',
        input.filters,
        TAG_CLASSES.filter,
    );
    if (filterSection) {
        filterSection.classList.add('mt-3');
        body.appendChild(filterSection);
    }

    appendIfPresent(body, buildMetadataBox(input.metadata));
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

function buildStatColumn(label, value, valueClass) {
    const col = el('div');
    col.appendChild(el('div', 'text-muted-dark text-sm', label));
    const className = valueClass
        ? `font-bold text-lg ${valueClass}`
        : 'font-bold text-lg';
    col.appendChild(el('div', className, value));
    return col;
}

function buildOutputCard(output, prevOutput) {
    const hasChanged = hasDataChanged(output, prevOutput, ['currentInput']);

    const { card, body } = createMetadataCard(
        output.name,
        output.type,
        CARD_HEADER_CLASSES.output,
        hasChanged,
    );

    const statsBox = el('div', 'content-box mb-4');
    const inputValueClass = output.currentInput ? 'text-success' : 'text-faint';
    const timingStats = el('div', 'output-stats mt-4 pt-4 border-t');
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

    const tagsContainer = el('div', 'space-y-4');

    appendIfPresent(
        tagsContainer,
        buildBadgeSection(
            'Inputs (priority order)',
            output.inputs,
            TAG_CLASSES.input,
        ),
    );
    appendIfPresent(
        tagsContainer,
        buildBadgeSection(
            'Formatters',
            output.formatters,
            TAG_CLASSES.formatter,
        ),
    );

    body.appendChild(tagsContainer);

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
