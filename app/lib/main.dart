import 'dart:async';
import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'ffi/meshsend_bridge.dart';
import 'updater.dart';
import 'widgets/qr_sheet.dart';

const _buyMeACoffeeUrl = 'https://buymeacoffee.com/karlbasaong';
const _appVersion = '0.1.15';

void main() {
  runApp(const MeshSendApp());
}

class MeshSendApp extends StatelessWidget {
  const MeshSendApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'MeshSend',
      debugShowCheckedModeBanner: false,
      theme: ThemeData(
        colorSchemeSeed: const Color(0xFF2563EB),
        useMaterial3: true,
        brightness: Brightness.light,
      ),
      darkTheme: ThemeData(
        colorSchemeSeed: const Color(0xFF3B82F6),
        useMaterial3: true,
        brightness: Brightness.dark,
      ),
      home: const HomeScreen(),
    );
  }
}

class HomeScreen extends StatefulWidget {
  const HomeScreen({super.key});

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  MeshSendBridge? _bridge;
  NodeInfo? _nodeInfo;
  String? _startupError;

  List<MeshPeer> _discoveredPeers = const [];
  final List<MeshPeer> _manualPeers = [];
  final Set<String> _selectedIds = {};
  final List<ReceivedTextMessage> _receivedTexts = [];
  final Map<String, FileReceiveEvent> _activeReceives = {};
  final List<FileReceiveEvent> _receivedFiles = [];

  TransferProgress? _progress;
  bool _sending = false;
  bool _pauseRequested = false;
  ({String sessionId, List<String> paths, List<MeshPeer> targets, String pin})?
      _pausedTransfer;
  final TextEditingController _sendPinController = TextEditingController();
  UpdateInfo? _availableUpdate;
  bool _updating = false;
  double? _updateProgress;
  Timer? _pollTimer;
  StreamSubscription<TransferProgress>? _progressSub;

  @override
  void initState() {
    super.initState();
    _initCore();
    _checkUpdatesSilently();
  }

  Future<void> _checkUpdatesSilently({bool notifyIfCurrent = false}) async {
    try {
      final info = await checkForUpdate(_appVersion);
      if (!mounted) return;
      if (info != null) {
        setState(() => _availableUpdate = info);
      } else if (notifyIfCurrent) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('MeshSend is up to date (v$_appVersion)')),
        );
      }
    } catch (_) {
      if (notifyIfCurrent && mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Could not reach GitHub to check for updates')),
        );
      }
    }
  }

  Future<void> _applyUpdate() async {
    final info = _availableUpdate;
    if (info == null || _updating) return;
    setState(() {
      _updating = true;
      _updateProgress = 0;
    });
    try {
      final msg = await downloadAndApplyUpdate(
        info,
        onProgress: (f) {
          if (mounted) setState(() => _updateProgress = f);
        },
      );
      if (mounted) {
        setState(() {
          _updating = false;
          _updateProgress = null;
        });
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _updating = false;
          _updateProgress = null;
        });
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Update failed: $e')),
        );
      }
    }
  }

  void _initCore() {
    try {
      final bridge = MeshSendBridge();
      final info = bridge.start(enableTailcat: true);
      _bridge = bridge;
      _nodeInfo = info;
      _progressSub = bridge.progressStream.listen((p) {
        if (mounted) setState(() => _progress = p);
      });
      _pollNode();
      _pollTimer = Timer.periodic(const Duration(seconds: 1), (_) => _pollNode());
    } catch (e) {
      setState(() => _startupError = e.toString());
    }
  }

  void _pollNode() {
    final bridge = _bridge;
    if (bridge == null) return;
    try {
      final list = bridge.listPeers();
      final incomingTexts = bridge.pollReceivedText();
      final fileEvents = bridge.pollFileEvents();
      if (mounted) {
        setState(() {
          _discoveredPeers = list;
          if (incomingTexts.isNotEmpty) {
            _receivedTexts.insertAll(0, incomingTexts.reversed);
          }
          for (final ev in fileEvents) {
            if (ev.status == 'completed') {
              _activeReceives.remove(ev.sessionId);
              _receivedFiles.insert(0, ev);
            } else {
              _activeReceives[ev.sessionId] = ev;
            }
          }
        });
      }
    } catch (_) {}
  }

  List<MeshPeer> get _allPeers {
    final byId = <String, MeshPeer>{};
    for (final p in _discoveredPeers) {
      byId[p.deviceId] = p;
    }
    for (final p in _manualPeers) {
      byId.putIfAbsent(p.deviceId, () => p);
    }
    return byId.values.toList();
  }

  List<MeshPeer> get _selectedPeers =>
      _allPeers.where((p) => _selectedIds.contains(p.deviceId)).toList();

  Future<void> _revealInFileManager(String filePath) async {
    try {
      if (Platform.isMacOS) {
        await Process.run('open', ['-R', filePath]);
      } else if (Platform.isWindows) {
        final winPath = filePath.replaceAll('/', '\\');
        await Process.run('explorer.exe', ['/select,', winPath]);
      } else if (Platform.isLinux) {
        await Process.run('xdg-open', [File(filePath).parent.path]);
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Could not open folder: $e')),
        );
      }
    }
  }

  Future<void> _pickDownloadFolder() async {
    final bridge = _bridge;
    if (bridge == null) return;
    final selected = await FilePicker.platform.getDirectoryPath(
      dialogTitle: 'Select MeshSend Download Folder',
      initialDirectory: _nodeInfo?.outputDir,
    );
    if (selected == null || selected.isEmpty) return;
    try {
      final saved = bridge.setOutputDir(selected);
      if (mounted) {
        setState(() => _nodeInfo = _nodeInfo?.copyWith(outputDir: saved));
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Download folder set to $saved')),
        );
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Could not update folder: $e')),
        );
      }
    }
  }

  Future<void> _openSettingsDialog() async {
    final bridge = _bridge;
    if (bridge == null) return;
    final res = await showDialog<({String dir, String pin})>(
      context: context,
      builder: (_) => _SettingsDialog(
        initialDir: _nodeInfo?.outputDir ?? '',
        initialPin: _nodeInfo?.pin ?? '',
        onCheckUpdates: () => _checkUpdatesSilently(notifyIfCurrent: true),
      ),
    );
    if (res == null || !mounted) return;
    try {
      var updated = _nodeInfo;
      if (res.dir.isNotEmpty && res.dir != _nodeInfo?.outputDir) {
        final savedDir = bridge.setOutputDir(res.dir);
        updated = updated?.copyWith(outputDir: savedDir);
      }
      final savedPin = bridge.setPin(res.pin);
      updated = updated?.copyWith(pin: savedPin);
      if (mounted) setState(() => _nodeInfo = updated);
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Could not save settings: $e')),
        );
      }
    }
  }

  Future<String?> _promptForPin({String? errorText}) async {
    final pin = await showDialog<String>(
      context: context,
      builder: (_) => _PinPromptDialog(errorText: errorText),
    );
    return (pin == null || pin.isEmpty) ? null : pin;
  }

  void _showErrorSnackBar(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(message),
          backgroundColor: Theme.of(context).colorScheme.error,
          duration: const Duration(seconds: 5),
        ),
      );
  }

  void _openSupportDialog() {
    showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Row(
          children: [
            Icon(Icons.coffee_rounded),
            SizedBox(width: 8),
            Text('Support MeshSend'),
          ],
        ),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ClipRRect(
              borderRadius: BorderRadius.circular(12),
              child: Image.asset(
                'assets/buymeacoffee-qr.png',
                width: 200,
                height: 200,
                fit: BoxFit.contain,
              ),
            ),
            const SizedBox(height: 12),
            const SelectableText(
              _buyMeACoffeeUrl,
              style: TextStyle(fontWeight: FontWeight.w500),
            ),
          ],
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Close')),
          FilledButton.icon(
            onPressed: () {
              Clipboard.setData(const ClipboardData(text: _buyMeACoffeeUrl));
              Navigator.pop(ctx);
              ScaffoldMessenger.of(context).showSnackBar(
                const SnackBar(content: Text('Copied buymeacoffee.com/karlbasaong')),
              );
            },
            icon: const Icon(Icons.copy, size: 18),
            label: const Text('Copy Link'),
          ),
        ],
      ),
    );
  }

  Future<void> _pickAndSendFiles() async {
    final bridge = _bridge;
    final targets = _selectedPeers;
    if (bridge == null || targets.isEmpty) return;

    final result = await FilePicker.platform.pickFiles(allowMultiple: true);
    if (result == null) return;
    final paths = result.paths.whereType<String>().toList();
    if (paths.isEmpty) return;

    final sessionId = 'gui-${DateTime.now().microsecondsSinceEpoch}';
    final presetPin = _sendPinController.text.trim();
    await _sendFilesWithPinRetry(bridge, paths, targets, pin: presetPin, sessionId: sessionId);
  }

  void _pauseActiveSend() {
    if (!_sending) return;
    setState(() => _pauseRequested = true);
    _bridge?.cancelSend();
  }

  Future<void> _resumePausedSend() async {
    final bridge = _bridge;
    final paused = _pausedTransfer;
    if (bridge == null || paused == null || _sending) return;
    await _sendFilesWithPinRetry(
      bridge,
      paused.paths,
      paused.targets,
      pin: paused.pin,
      sessionId: paused.sessionId,
    );
  }

  Future<void> _sendFilesWithPinRetry(
    MeshSendBridge bridge,
    List<String> paths,
    List<MeshPeer> targets, {
    required String pin,
    required String sessionId,
  }) async {
    setState(() {
      _sending = true;
      _pauseRequested = false;
      _pausedTransfer = (
        sessionId: sessionId,
        paths: paths,
        targets: targets,
        pin: pin,
      );
    });
    try {
      await bridge.sendFiles(paths, targets, pin: pin, sessionId: sessionId);
      if (mounted) {
        setState(() {
          _pausedTransfer = null;
          _progress = null;
        });
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Sent ${paths.length} file(s) to ${targets.length} peer(s)')),
        );
      }
    } catch (e) {
      if (mounted && _pauseRequested) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Transfer paused — click Resume to continue')),
        );
        return;
      }
      if (mounted && e.toString().toLowerCase().contains('invalid pin')) {
        setState(() {
          _sending = false;
          _pausedTransfer = null;
        });
        final errHint = pin.isNotEmpty ? 'Incorrect PIN. Please try again.' : null;
        final enteredPin = await _promptForPin(errorText: errHint);
        if (enteredPin != null) {
          await _sendFilesWithPinRetry(
            bridge,
            paths,
            targets,
            pin: enteredPin,
            sessionId: sessionId,
          );
        } else {
          _showErrorSnackBar(
            pin.isNotEmpty
                ? 'File send failed: incorrect PIN'
                : 'File send cancelled: receiver requires a PIN',
          );
        }
        return;
      }
      if (mounted) {
        setState(() {
          _pausedTransfer = null;
          _progress = null;
        });
        _showErrorSnackBar('File send failed: $e');
      }
    } finally {
      if (mounted) {
        setState(() {
          _sending = false;
          _pauseRequested = false;
          if (_pausedTransfer == null) {
            _progress = null;
          }
        });
      }
    }
  }

  Future<void> _sendTextDialog() async {
    final bridge = _bridge;
    final targets = _selectedPeers;
    if (bridge == null || targets.isEmpty) return;

    final text = await showDialog<String>(
      context: context,
      builder: (_) => _SendTextDialog(peerCount: targets.length),
    );
    if (text == null || text.isEmpty) return;

    await _sendTextWithPinRetry(
      bridge,
      text,
      targets,
      pin: _sendPinController.text.trim(),
    );
  }

  Future<void> _sendTextWithPinRetry(
    MeshSendBridge bridge,
    String text,
    List<MeshPeer> targets, {
    required String pin,
  }) async {
    try {
      await bridge.sendText(text, targets, pin: pin);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Text sent')),
        );
      }
    } catch (e) {
      if (mounted && e.toString().toLowerCase().contains('invalid pin')) {
        final errHint = pin.isNotEmpty ? 'Incorrect PIN. Please try again.' : null;
        final enteredPin = await _promptForPin(errorText: errHint);
        if (enteredPin != null) {
          await _sendTextWithPinRetry(bridge, text, targets, pin: enteredPin);
        } else {
          _showErrorSnackBar(
            pin.isNotEmpty
                ? 'Send text failed: incorrect PIN'
                : 'Send text cancelled: receiver requires a PIN',
          );
        }
        return;
      }
      _showErrorSnackBar('Send text failed: $e');
    }
  }

  Future<void> _openQrSheet() async {
    final peer = await showModalBottomSheet<MeshPeer>(
      context: context,
      isScrollControlled: true,
      builder: (_) => QrPairingSheet(tailcatUri: _nodeInfo?.tailcatUri ?? ''),
    );
    if (peer != null && mounted) {
      setState(() {
        _manualPeers.removeWhere((p) => p.deviceId == peer.deviceId);
        _manualPeers.add(peer);
        _selectedIds.add(peer.deviceId);
      });
    }
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    _progressSub?.cancel();
    _sendPinController.dispose();
    _bridge?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final peers = _allPeers;
    return Scaffold(
      appBar: AppBar(
        title: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Image.asset('assets/meshsend_icon.png', width: 26, height: 26),
            const SizedBox(width: 8),
            const Text('MeshSend'),
            const SizedBox(width: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
              decoration: BoxDecoration(
                color: Theme.of(context).colorScheme.surfaceContainerHighest,
                borderRadius: BorderRadius.circular(6),
              ),
              child: Text(
                'v$_appVersion',
                style: Theme.of(context).textTheme.labelSmall,
              ),
            ),
          ],
        ),
        actions: [
          IconButton(
            tooltip: 'Buy Me a Coffee',
            icon: const Icon(Icons.coffee_outlined),
            onPressed: _openSupportDialog,
          ),
          IconButton(
            tooltip: 'Settings (Download Folder & PIN)',
            icon: const Icon(Icons.settings_outlined),
            onPressed: _openSettingsDialog,
          ),
          IconButton(
            tooltip: 'QR Pair / Add Peer',
            icon: const Icon(Icons.qr_code_2),
            onPressed: _openQrSheet,
          ),
          IconButton(
            tooltip: 'Refresh peers',
            icon: const Icon(Icons.refresh),
            onPressed: _pollNode,
          ),
        ],
      ),
      body: Column(
        children: [
          if (_availableUpdate != null)
            MaterialBanner(
              leading: const Icon(Icons.system_update_alt),
              content: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text('MeshSend v${_availableUpdate!.version} is available'),
                  if (_updating)
                    Padding(
                      padding: const EdgeInsets.only(top: 6),
                      child: LinearProgressIndicator(value: _updateProgress),
                    ),
                ],
              ),
              actions: [
                TextButton(
                  onPressed: _updating
                      ? null
                      : () => setState(() => _availableUpdate = null),
                  child: const Text('Later'),
                ),
                FilledButton(
                  onPressed: _updating ? null : _applyUpdate,
                  child: Text(_updating ? 'Downloading…' : 'Update'),
                ),
              ],
            ),
          if (_startupError != null)
            MaterialBanner(
              content: Text('Native core error: $_startupError'),
              actions: [
                TextButton(
                  onPressed: () {
                    setState(() => _startupError = null);
                    _initCore();
                  },
                  child: const Text('Retry'),
                ),
              ],
            )
          else if (_nodeInfo != null)
            ListTile(
              dense: true,
              leading: const Icon(Icons.radar),
              title: Text(_nodeInfo!.displayName),
              subtitle: Text(
                'Listening on ${_nodeInfo!.addr}  •  Downloads: ${_nodeInfo!.outputDir}',
                overflow: TextOverflow.ellipsis,
              ),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (_nodeInfo!.pin.isNotEmpty)
                    const Padding(
                      padding: EdgeInsets.only(right: 6),
                      child: Chip(
                        avatar: Icon(Icons.lock, size: 14),
                        label: Text('PIN On'),
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  IconButton(
                    tooltip: 'Change download folder',
                    icon: const Icon(Icons.folder_outlined, size: 20),
                    onPressed: _pickDownloadFolder,
                  ),
                  if (_nodeInfo!.tailcatUri.isNotEmpty)
                    const Chip(label: Text('Tailcat Ready')),
                ],
              ),
            ),
          if (_sending)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        LinearProgressIndicator(value: _progress?.fraction),
                        const SizedBox(height: 4),
                        Text(
                          _progress == null
                              ? 'Starting transfer…'
                              : 'Sending [${_progress!.mode}] ${_progress!.target} — '
                                  '${_progress!.chunksDone}/${_progress!.totalChunks} chunks',
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 10),
                  FilledButton.tonalIcon(
                    onPressed: _pauseActiveSend,
                    icon: const Icon(Icons.pause, size: 18),
                    label: const Text('Pause'),
                  ),
                ],
              ),
            )
          else if (_pausedTransfer != null)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        LinearProgressIndicator(value: _progress?.fraction ?? 0),
                        const SizedBox(height: 4),
                        Text(
                          'Paused (${_pausedTransfer!.paths.length} file(s)) — ready to resume',
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 8),
                  FilledButton.icon(
                    onPressed: _resumePausedSend,
                    icon: const Icon(Icons.play_arrow, size: 18),
                    label: const Text('Resume'),
                  ),
                  const SizedBox(width: 6),
                  TextButton(
                    onPressed: () => setState(() {
                      _pausedTransfer = null;
                      _progress = null;
                    }),
                    child: const Text('Cancel'),
                  ),
                ],
              ),
            ),
          for (final rx in _activeReceives.values)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  LinearProgressIndicator(value: rx.fraction),
                  const SizedBox(height: 4),
                  Text(
                    'Receiving ${rx.fileNames.join(", ")} from ${rx.sender} — '
                    '${rx.chunksDone}/${rx.totalChunks} chunks',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ),
            ),
          if (_receivedFiles.isNotEmpty) ...[
            const Divider(height: 1),
            Container(
              constraints: const BoxConstraints(maxHeight: 180),
              color: Theme.of(context).colorScheme.surfaceContainerLow,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 8, 8, 4),
                    child: Row(
                      children: [
                        const Icon(Icons.download_done_rounded, size: 16),
                        const SizedBox(width: 6),
                        Text(
                          'Received Files (${_receivedFiles.length})',
                          style: Theme.of(context).textTheme.labelLarge,
                        ),
                        const Spacer(),
                        TextButton(
                          onPressed: () => setState(_receivedFiles.clear),
                          child: const Text('Clear'),
                        ),
                      ],
                    ),
                  ),
                  Flexible(
                    child: ListView.separated(
                      shrinkWrap: true,
                      padding: const EdgeInsets.fromLTRB(16, 0, 16, 10),
                      itemCount: _receivedFiles.length,
                      separatorBuilder: (_, __) => const SizedBox(height: 6),
                      itemBuilder: (ctx, i) {
                        final ev = _receivedFiles[i];
                        final firstPath =
                            ev.savedPaths.isNotEmpty ? ev.savedPaths.first : '';
                        return Card(
                          margin: EdgeInsets.zero,
                          child: Padding(
                            padding: const EdgeInsets.symmetric(
                                horizontal: 10, vertical: 8),
                            child: Row(
                              children: [
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        ev.fileNames.join(', '),
                                        style: const TextStyle(
                                            fontWeight: FontWeight.w600),
                                        overflow: TextOverflow.ellipsis,
                                      ),
                                      Text(
                                        'From ${ev.sender} • $firstPath',
                                        style: Theme.of(context).textTheme.bodySmall,
                                        overflow: TextOverflow.ellipsis,
                                      ),
                                    ],
                                  ),
                                ),
                                if (firstPath.isNotEmpty) ...[
                                  IconButton(
                                    tooltip: 'Copy file path',
                                    icon: const Icon(Icons.copy, size: 18),
                                    onPressed: () {
                                      Clipboard.setData(
                                          ClipboardData(text: firstPath));
                                      ScaffoldMessenger.of(context).showSnackBar(
                                        const SnackBar(
                                            content: Text('Copied file path')),
                                      );
                                    },
                                  ),
                                  IconButton(
                                    tooltip: 'Show in folder',
                                    icon: const Icon(Icons.folder_open, size: 18),
                                    onPressed: () =>
                                        _revealInFileManager(firstPath),
                                  ),
                                ],
                              ],
                            ),
                          ),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
          ],
          if (_receivedTexts.isNotEmpty) ...[
            const Divider(height: 1),
            Container(
              constraints: const BoxConstraints(maxHeight: 200),
              color: Theme.of(context).colorScheme.surfaceContainerLow,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(16, 8, 8, 4),
                    child: Row(
                      children: [
                        const Icon(Icons.inbox_outlined, size: 16),
                        const SizedBox(width: 6),
                        Text(
                          'Received Text (${_receivedTexts.length})',
                          style: Theme.of(context).textTheme.labelLarge,
                        ),
                        const Spacer(),
                        TextButton(
                          onPressed: () => setState(_receivedTexts.clear),
                          child: const Text('Clear'),
                        ),
                      ],
                    ),
                  ),
                  Flexible(
                    child: ListView.separated(
                      shrinkWrap: true,
                      padding: const EdgeInsets.fromLTRB(16, 0, 16, 10),
                      itemCount: _receivedTexts.length,
                      separatorBuilder: (_, __) => const SizedBox(height: 6),
                      itemBuilder: (ctx, i) {
                        final msg = _receivedTexts[i];
                        return Card(
                          margin: EdgeInsets.zero,
                          child: Padding(
                            padding: const EdgeInsets.all(10),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        msg.sender,
                                        style: Theme.of(context).textTheme.labelSmall,
                                      ),
                                      const SizedBox(height: 2),
                                      SelectableText(msg.text),
                                    ],
                                  ),
                                ),
                                IconButton(
                                  tooltip: 'Copy text',
                                  icon: const Icon(Icons.copy, size: 18),
                                  onPressed: () {
                                    Clipboard.setData(ClipboardData(text: msg.text));
                                    ScaffoldMessenger.of(context).showSnackBar(
                                      const SnackBar(content: Text('Copied received text')),
                                    );
                                  },
                                ),
                              ],
                            ),
                          ),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
          ],
          const Divider(height: 1),
          Expanded(
            child: peers.isEmpty
                ? const Center(
                    child: Text(
                      'Scanning LAN & Tailnet for peers…\nOr tap QR to add a peer by Tailcat URI or IP.',
                      textAlign: TextAlign.center,
                    ),
                  )
                : ListView.builder(
                    itemCount: peers.length,
                    itemBuilder: (ctx, i) {
                      final peer = peers[i];
                      final selected = _selectedIds.contains(peer.deviceId);
                      return CheckboxListTile(
                        value: selected,
                        onChanged: (v) {
                          setState(() {
                            if (v == true) {
                              _selectedIds.add(peer.deviceId);
                            } else {
                              _selectedIds.remove(peer.deviceId);
                            }
                          });
                        },
                        title: Row(
                          children: [
                            Flexible(child: Text(peer.displayName)),
                            if (peer.wired) ...[
                              const SizedBox(width: 6),
                              const Icon(Icons.settings_ethernet, size: 16),
                            ],
                          ],
                        ),
                        subtitle: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(peer.primaryAddr),
                            const SizedBox(height: 4),
                            Wrap(
                              spacing: 6,
                              runSpacing: 4,
                              children: peer.endpoints
                                  .map((e) => e.kind)
                                  .toSet()
                                  .map((kind) => _RouteBadge(kind: kind))
                                  .toList(),
                            ),
                          ],
                        ),
                      );
                    },
                  ),
          ),
        ],
      ),
      bottomNavigationBar: SafeArea(
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              SizedBox(
                width: 132,
                child: TextField(
                  controller: _sendPinController,
                  obscureText: true,
                  decoration: const InputDecoration(
                    hintText: 'PIN (opt)',
                    prefixIcon: Icon(Icons.lock_outline, size: 16),
                    border: OutlineInputBorder(),
                    isDense: true,
                    contentPadding:
                        EdgeInsets.symmetric(horizontal: 8, vertical: 10),
                  ),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: FilledButton.icon(
                  onPressed: (_sending || _selectedIds.isEmpty) ? null : _pickAndSendFiles,
                  icon: const Icon(Icons.upload_file),
                  label: Text(
                    _selectedIds.isEmpty
                        ? 'Select Peers'
                        : 'Send Files (${_selectedIds.length})',
                  ),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton.tonalIcon(
                onPressed: (_sending || _selectedIds.isEmpty) ? null : _sendTextDialog,
                icon: const Icon(Icons.chat_bubble_outline),
                label: const Text('Send Text'),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _RouteBadge extends StatelessWidget {
  final String kind;
  const _RouteBadge({required this.kind});

  Color get _color => switch (kind) {
        'LAN' => const Color(0xFF10B981),
        'Tailnet' => const Color(0xFF3B82F6),
        'Tailcat P2P' => const Color(0xFF8B5CF6),
        'DERP' => const Color(0xFFF59E0B),
        _ => Colors.grey,
      };

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(
        color: _color.withValues(alpha: 0.15),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: _color.withValues(alpha: 0.5)),
      ),
      child: Text(
        kind,
        style: TextStyle(color: _color, fontSize: 12, fontWeight: FontWeight.w600),
      ),
    );
  }
}

class _SettingsDialog extends StatefulWidget {
  final String initialDir;
  final String initialPin;
  final VoidCallback onCheckUpdates;

  const _SettingsDialog({
    required this.initialDir,
    required this.initialPin,
    required this.onCheckUpdates,
  });

  @override
  State<_SettingsDialog> createState() => _SettingsDialogState();
}

class _SettingsDialogState extends State<_SettingsDialog> {
  late final TextEditingController _pathController;
  late final TextEditingController _pinController;

  @override
  void initState() {
    super.initState();
    _pathController = TextEditingController(text: widget.initialDir);
    _pinController = TextEditingController(text: widget.initialPin);
  }

  @override
  void dispose() {
    _pathController.dispose();
    _pinController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Settings'),
      content: SizedBox(
        width: 440,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Download Folder', style: TextStyle(fontWeight: FontWeight.w600)),
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _pathController,
                    decoration: const InputDecoration(
                      border: OutlineInputBorder(),
                      isDense: true,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton.tonalIcon(
                  onPressed: () async {
                    final picked = await FilePicker.platform.getDirectoryPath(
                      dialogTitle: 'Choose Download Folder',
                      initialDirectory: _pathController.text,
                    );
                    if (picked != null && picked.isNotEmpty && mounted) {
                      _pathController.text = picked;
                    }
                  },
                  icon: const Icon(Icons.folder_open, size: 18),
                  label: const Text('Browse'),
                ),
              ],
            ),
            const SizedBox(height: 16),
            const Text('Receiver PIN (Optional Security)', style: TextStyle(fontWeight: FontWeight.w600)),
            const SizedBox(height: 6),
            TextField(
              controller: _pinController,
              decoration: const InputDecoration(
                hintText: 'Leave empty to allow any sender',
                helperText: 'When set, senders must enter this PIN before sending files or text.',
                border: OutlineInputBorder(),
                isDense: true,
                prefixIcon: Icon(Icons.lock_outline, size: 18),
              ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton.icon(
          onPressed: () {
            Navigator.pop(context);
            widget.onCheckUpdates();
          },
          icon: const Icon(Icons.system_update_alt, size: 18),
          label: const Text('Check for Updates'),
        ),
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        FilledButton(
          onPressed: () => Navigator.pop(
            context,
            (dir: _pathController.text.trim(), pin: _pinController.text.trim()),
          ),
          child: const Text('Save'),
        ),
      ],
    );
  }
}

class _PinPromptDialog extends StatefulWidget {
  final String? errorText;
  const _PinPromptDialog({this.errorText});

  @override
  State<_PinPromptDialog> createState() => _PinPromptDialogState();
}

class _PinPromptDialogState extends State<_PinPromptDialog> {
  final _controller = TextEditingController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Row(
        children: [
          Icon(Icons.lock_outline),
          SizedBox(width: 8),
          Text('Receiver PIN Required'),
        ],
      ),
      content: TextField(
        controller: _controller,
        autofocus: true,
        obscureText: true,
        decoration: InputDecoration(
          hintText: 'Enter receiver PIN',
          errorText: widget.errorText,
          border: const OutlineInputBorder(),
        ),
        onSubmitted: (v) => Navigator.pop(context, v.trim()),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        FilledButton(
          onPressed: () => Navigator.pop(context, _controller.text.trim()),
          child: const Text('Send'),
        ),
      ],
    );
  }
}

class _SendTextDialog extends StatefulWidget {
  final int peerCount;
  const _SendTextDialog({required this.peerCount});

  @override
  State<_SendTextDialog> createState() => _SendTextDialogState();
}

class _SendTextDialogState extends State<_SendTextDialog> {
  final _controller = TextEditingController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text('Send text to ${widget.peerCount} peer(s)'),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            TextField(
              controller: _controller,
              maxLines: 5,
              autofocus: true,
              decoration: const InputDecoration(
                hintText: 'Type or paste text to send…',
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 6),
            TextButton.icon(
              onPressed: () async {
                final clip = await Clipboard.getData(Clipboard.kTextPlain);
                if (clip?.text != null && mounted) _controller.text = clip!.text!;
              },
              icon: const Icon(Icons.paste, size: 16),
              label: const Text('Paste from clipboard'),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        FilledButton(
          onPressed: () => Navigator.pop(context, _controller.text),
          child: const Text('Send'),
        ),
      ],
    );
  }
}
