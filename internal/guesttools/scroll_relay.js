// Guest side of the Guest Tools scroll relay. Reads NDJSON scroll events from
// the host and posts them as continuous (touchpad-style) scroll-wheel events.
// Each line is {"dx":points,"dy":points,"phase":kCGScrollPhase}; "{}" lines
// are keep-alives. Exits when the stream ends; guest-tools.sh restarts it.
ObjC.import('Foundation')
ObjC.import('CoreGraphics')
ObjC.import('ApplicationServices')

// CGEventTypes.h. CGEventCreateScrollWheelEvent is variadic and cannot be
// called through the JXA bridge, so the event is assembled field by field.
const kCGEventScrollWheel = 22
const kCGHIDEventTap = 0
const DeltaAxis1 = 11, DeltaAxis2 = 12
const IsContinuous = 88
const FixedPtDeltaAxis1 = 93, FixedPtDeltaAxis2 = 94
const PointDeltaAxis1 = 96, PointDeltaAxis2 = 97
const ScrollPhase = 99
const MomentumPhase = 123
const VALID_PHASES = [1, 2, 4, 8]
// CGEventCreate follows the Create rule, but releasing bridge-managed refs has
// crashed osascript before (see active-window-reporter.js). Rather than risk
// that, the relay exits after a bounded number of events and is restarted.
const MAX_EVENTS = 20000
const STATUS_INTERVAL_MS = 30000

function curlConfig(url, token, extra) {
    return ['url = ' + JSON.stringify(url), 'header = ' + JSON.stringify('Authorization: Bearer ' + token)]
        .concat(extra || []).join('\n') + '\n'
}

function launchCurl(args, config) {
    const task = $.NSTask.alloc.init
    const input = $.NSPipe.pipe
    const output = $.NSPipe.pipe
    task.launchPath = '/usr/bin/curl'
    task.arguments = $(['-q', '-4', '--noproxy', '*'].concat(args, ['-K', '-']))
    task.standardInput = input
    task.standardOutput = output
    task.standardError = $.NSFileHandle.fileHandleWithNullDevice
    task.launch
    try { input.fileHandleForWriting.writeData($(config).dataUsingEncoding($.NSUTF8StringEncoding)) }
    finally { input.fileHandleForWriting.closeFile }
    return {task, output: output.fileHandleForReading}
}

function trusted(prompt) {
    if (prompt) {
        try { return !!$.AXIsProcessTrustedWithOptions($({AXTrustedCheckOptionPrompt: true})) } catch (_) {}
    }
    try { return !!$.AXIsProcessTrusted() } catch (_) { return false }
}

function postStatus(url, token, isTrusted) {
    const curl = launchCurl(['-sm', '2', '-o', '/dev/null', '-w', '%{http_code}'], curlConfig(url, token, [
        'header = "Content-Type: application/json"',
        'data-raw = ' + JSON.stringify(JSON.stringify({trusted: isTrusted})),
    ]))
    const data = curl.output.readDataToEndOfFile
    curl.task.waitUntilExit
    return curl.task.terminationStatus === 0 ? Number($.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding).js) : 0
}

function clamp(v) {
    return Number.isInteger(v) ? Math.max(-4096, Math.min(4096, v)) : 0
}

function postScroll(ev) {
    const dx = clamp(ev.dx), dy = clamp(ev.dy)
    if (!VALID_PHASES.includes(ev.phase)) return false
    const event = $.CGEventCreate(null)
    if (!event) return false
    $.CGEventSetType(event, kCGEventScrollWheel)
    $.CGEventSetIntegerValueField(event, IsContinuous, 1)
    $.CGEventSetIntegerValueField(event, ScrollPhase, ev.phase)
    $.CGEventSetIntegerValueField(event, MomentumPhase, 0)
    $.CGEventSetIntegerValueField(event, PointDeltaAxis1, dy)
    $.CGEventSetIntegerValueField(event, PointDeltaAxis2, dx)
    $.CGEventSetDoubleValueField(event, FixedPtDeltaAxis1, dy / 10)
    $.CGEventSetDoubleValueField(event, FixedPtDeltaAxis2, dx / 10)
    $.CGEventSetIntegerValueField(event, DeltaAxis1, Math.round(dy / 10))
    $.CGEventSetIntegerValueField(event, DeltaAxis2, Math.round(dx / 10))
    $.CGEventPost(kCGHIDEventTap, event)
    return true
}

function run(args) {
    const generation = Number(args[0])
    if (!Number.isSafeInteger(generation) || generation <= 0) return
    const env = $.NSProcessInfo.processInfo.environment
    const hostValue = env.objectForKey($('REIMS_HOST_URL'))
    const tokenValue = env.objectForKey($('REIMS_TOKEN'))
    const host = hostValue && !hostValue.isNil() ? hostValue.js.replace(/\/+$/, '') : ''
    const token = tokenValue && !tokenValue.isNil() ? tokenValue.js : ''
    if (!/^http:\/\/(?:[a-z0-9.-]+|\[[0-9a-f:]+\]):\d{1,5}$/i.test(host) || !token || /[\r\n\0]/.test(token)) return
    const query = '?generation=' + generation
    const statusURL = host + '/v1/scroll-status' + query

    let isTrusted = trusted(args[1] === 'prompt')
    let code = postStatus(statusURL, token, isTrusted)
    if (code === 401 || code === 403 || code === 409) return
    let reportedAt = Date.now()

    const stream = launchCurl(['-sN', '--fail'], curlConfig(host + '/v1/scroll-stream' + query, token))
    let buffer = ''
    let posted = 0
    try {
        while (posted < MAX_EVENTS) {
            const data = stream.output.availableData
            if (!data || Number(data.length) === 0) return
            buffer += $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding).js
            if (buffer.length > 65536) return
            let newline
            while ((newline = buffer.indexOf('\n')) >= 0) {
                const line = buffer.slice(0, newline)
                buffer = buffer.slice(newline + 1)
                let ev
                try { ev = JSON.parse(line) } catch (_) { continue }
                if (ev && typeof ev === 'object' && 'phase' in ev && isTrusted && postScroll(ev)) posted++
            }
            if (Date.now() - reportedAt >= STATUS_INTERVAL_MS) {
                // Accessibility may be granted or revoked while the relay runs.
                isTrusted = trusted(false)
                code = postStatus(statusURL, token, isTrusted)
                if (code === 401 || code === 403 || code === 409) return
                reportedAt = Date.now()
            }
        }
    } finally {
        try { stream.task.terminate } catch (_) {}
    }
}
