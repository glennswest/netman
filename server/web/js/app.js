// Network Manager - Modern HTMX App

// Tab switching
function switchTab(tabName) {
    // Update nav links
    document.querySelectorAll('.sidebar .nav-link').forEach(link => {
        link.classList.remove('active');
        if (link.dataset.tab === tabName) {
            link.classList.add('active');
        }
    });

    // Update tab panels
    document.querySelectorAll('.tab-panel').forEach(panel => {
        panel.classList.remove('active');
    });

    const targetPanel = document.getElementById('tab-' + tabName);
    if (targetPanel) {
        targetPanel.classList.add('active');

        // Trigger HTMX load for revealed elements
        const htmxElements = targetPanel.querySelectorAll('[hx-trigger*="revealed"]');
        htmxElements.forEach(el => {
            htmx.trigger(el, 'revealed');
        });
    }

    // Update URL hash
    window.location.hash = tabName;
}

// Handle initial hash
document.addEventListener('DOMContentLoaded', function() {
    const hash = window.location.hash.replace('#', '');
    if (hash && document.getElementById('tab-' + hash)) {
        switchTab(hash);
    }
});

// Toast notification
function showToast(title, message, type = 'info') {
    const toast = document.getElementById('toast');
    const toastTitle = document.getElementById('toast-title');
    const toastBody = document.getElementById('toast-body');
    const toastIcon = document.getElementById('toast-icon');

    toastTitle.textContent = title;
    toastBody.textContent = message;

    // Set icon and color
    toastIcon.className = 'bi me-2';
    switch (type) {
        case 'success':
            toastIcon.classList.add('bi-check-circle-fill', 'text-success');
            break;
        case 'error':
            toastIcon.classList.add('bi-x-circle-fill', 'text-danger');
            break;
        case 'warning':
            toastIcon.classList.add('bi-exclamation-triangle-fill', 'text-warning');
            break;
        default:
            toastIcon.classList.add('bi-info-circle-fill', 'text-info');
    }

    const bsToast = new bootstrap.Toast(toast, { delay: 4000 });
    bsToast.show();
}

// Trigger scans
async function triggerScan(type) {
    const scanNames = {
        dhcp: 'DHCP',
        ping: 'Ping',
        dns: 'DNS',
        switch: 'Switch'
    };

    try {
        const response = await fetch(`/api/scan/${type}`, { method: 'POST' });
        const data = await response.json();

        if (response.ok) {
            showToast('Scan Started', `${scanNames[type]} scan initiated`, 'success');

            // Refresh stats after delay
            setTimeout(() => {
                htmx.trigger('#stats-cards', 'htmx:load');
            }, 3000);
        } else {
            showToast('Scan Failed', data.error || 'Unknown error', 'error');
        }
    } catch (err) {
        showToast('Error', 'Failed to trigger scan: ' + err.message, 'error');
    }
}

// Clear logs
async function clearLogs() {
    if (!confirm('Clear all logs?')) return;

    try {
        const response = await fetch('/api/logs', { method: 'DELETE' });

        if (response.ok) {
            showToast('Logs Cleared', 'All logs have been cleared', 'success');
            htmx.trigger('#log-output', 'htmx:load');
        } else {
            showToast('Error', 'Failed to clear logs', 'error');
        }
    } catch (err) {
        showToast('Error', 'Failed to clear logs: ' + err.message, 'error');
    }
}

// Process version response
document.body.addEventListener('htmx:afterSwap', function(evt) {
    if (evt.detail.target.id === 'version-info') {
        try {
            const data = JSON.parse(evt.detail.xhr.responseText);
            evt.detail.target.innerHTML = `<small class="text-muted">v${data.version}</small>`;
        } catch (e) {
            // Already HTML, leave as is
        }
    }
});

// Auto-scroll logs
document.body.addEventListener('htmx:afterSwap', function(evt) {
    if (evt.detail.target.id === 'log-output') {
        evt.detail.target.scrollTop = evt.detail.target.scrollHeight;
    }
});

// Handle HTMX errors
document.body.addEventListener('htmx:responseError', function(evt) {
    console.error('HTMX error:', evt.detail);
    showToast('Error', 'Failed to load content', 'error');
});

// Keyboard shortcuts
document.addEventListener('keydown', function(event) {
    if (event.target.tagName === 'INPUT' || event.target.tagName === 'TEXTAREA') return;

    // Number keys for tabs
    const tabMap = {
        '1': 'dashboard',
        '2': 'networks',
        '3': 'hosts',
        '4': 'activity',
        '5': 'logs'
    };

    if (tabMap[event.key]) {
        event.preventDefault();
        switchTab(tabMap[event.key]);
    }

    // R for refresh
    if (event.key === 'r' && !event.ctrlKey && !event.metaKey) {
        event.preventDefault();
        const activePanel = document.querySelector('.tab-panel.active');
        if (activePanel) {
            const refreshable = activePanel.querySelector('[hx-get]');
            if (refreshable) {
                htmx.trigger(refreshable, 'htmx:load');
            }
        }
        htmx.trigger('#stats-cards', 'htmx:load');
        showToast('Refreshing', 'Content refreshed', 'info');
    }
});
