import 'dart:async';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'ffi/meshsend_bridge.dart';
import 'widgets/qr_sheet.dart';

const _buyMeACoffeeUrl = 'https://buymeacoffee.com/karlbasaong';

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

  TransferProgress? _progress;
  bool _sending = false;
  Timer? _pollTimer;
  StreamSubscription<TransferProgress>? _progressSub;

  @override
  void initState() {
    super.initState();
    _initCore();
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
      final incoming = bridge.pollReceivedText();
      if (mounted) {
        setState(() {
          _discoveredPeers = list;
          if (incoming.isNotEmpty) {
            _receivedTexts.insertAll(0, incoming.reversed);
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
    final pathController = TextEditingController(text: _nodeInfo?.outputDir ?? '');
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Settings'),
        content: SizedBox(
          width: 420,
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
                      controller: pathController,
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
                        initialDirectory: pathController.text,
                      );
                      if (picked != null && picked.isNotEmpty) {
                        pathController.text = picked;
                      }
                    },
                    icon: const Icon(Icons.folder_open, size: 18),
                    label: const Text('Browse'),
                  ),
                ],
              ),
            ],
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          FilledButton(
            onPressed: () {
              final next = pathController.text.trim();
              if (next.isNotEmpty) {
                try {
                  final saved = bridge.setOutputDir(next);
                  if (mounted) {
                    setState(() => _nodeInfo = _nodeInfo?.copyWith(outputDir: saved));
                  }
                } catch (e) {
                  if (mounted) {
                    ScaffoldMessenger.of(context).showSnackBar(
                      SnackBar(content: Text('Invalid path: $e')),
                    );
                  }
                }
              }
              Navigator.pop(ctx);
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    pathController.dispose();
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

    setState(() {
      _sending = true;
      _progress = null;
    });
    try {
      await bridge.sendFiles(paths, targets);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Sent ${paths.length} file(s) to ${targets.length} peer(s)')),
        );
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Send failed: $e')),
        );
      }
    } finally {
      if (mounted) {
        setState(() {
          _sending = false;
          _progress = null;
        });
      }
    }
  }

  Future<void> _sendTextDialog() async {
    final bridge = _bridge;
    final targets = _selectedPeers;
    if (bridge == null || targets.isEmpty) return;

    final controller = TextEditingController();
    final text = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Send text to ${targets.length} peer(s)'),
        content: SizedBox(
          width: 420,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              TextField(
                controller: controller,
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
                  if (clip?.text != null) controller.text = clip!.text!;
                },
                icon: const Icon(Icons.paste, size: 16),
                label: const Text('Paste from clipboard'),
              ),
            ],
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, controller.text),
            child: const Text('Send'),
          ),
        ],
      ),
    );
    controller.dispose();
    if (text == null || text.isEmpty) return;

    try {
      await bridge.sendText(text, targets);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Text sent')),
        );
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Send text failed: $e')),
        );
      }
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
    _bridge?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final peers = _allPeers;
    return Scaffold(
      appBar: AppBar(
        title: const Text('MeshSend'),
        actions: [
          IconButton(
            tooltip: 'Buy Me a Coffee',
            icon: const Icon(Icons.coffee_outlined),
            onPressed: _openSupportDialog,
          ),
          IconButton(
            tooltip: 'Download Folder Settings',
            icon: const Icon(Icons.settings_outlined),
            onPressed: _openSettingsDialog,
          ),
          IconButton(
            tooltip: 'QR Pair / Tailcat',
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
          if (_sending && _progress != null)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  LinearProgressIndicator(value: _progress!.fraction),
                  const SizedBox(height: 4),
                  Text(
                    '[${_progress!.mode}] ${_progress!.target} — '
                    '${_progress!.chunksDone}/${_progress!.totalChunks} chunks',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ),
            ),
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
                      'Scanning LAN & Tailnet for peers…\nOr tap QR to add a remote Tailcat peer.',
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
