import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:mobile_scanner/mobile_scanner.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../ffi/meshsend_bridge.dart';

/// Modal sheet for showing this device's meshsend://tc... QR code
/// and scanning or pasting a remote peer's Tailcat address.
class QrPairingSheet extends StatefulWidget {
  final String tailcatUri;

  const QrPairingSheet({super.key, required this.tailcatUri});

  @override
  State<QrPairingSheet> createState() => _QrPairingSheetState();
}

class _QrPairingSheetState extends State<QrPairingSheet> {
  final _manualController = TextEditingController();
  bool _handledScan = false;

  @override
  void dispose() {
    _manualController.dispose();
    super.dispose();
  }

  void _acceptUri(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return;
    if (!trimmed.startsWith('meshsend://tc') && !trimmed.startsWith('tc')) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Expected a meshsend://tc... or tc... address')),
      );
      return;
    }
    Navigator.of(context).pop(MeshPeer.fromTailcatUri(trimmed));
  }

  @override
  Widget build(BuildContext context) {
    final isMobile = Platform.isIOS || Platform.isAndroid;
    return DefaultTabController(
      length: 2,
      child: SafeArea(
        child: SizedBox(
          height: 460,
          child: Column(
            children: [
              const TabBar(
                tabs: [
                  Tab(icon: Icon(Icons.qr_code_2), text: 'My QR'),
                  Tab(icon: Icon(Icons.qr_code_scanner), text: 'Scan / Paste'),
                ],
              ),
              Expanded(
                child: TabBarView(
                  children: [
                    _buildMyQrTab(context),
                    _buildScanTab(context, isMobile),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildMyQrTab(BuildContext context) {
    if (widget.tailcatUri.isEmpty) {
      return const Center(
        child: Padding(
          padding: EdgeInsets.all(24),
          child: Text(
            'Tailcat listener is not active. Enable Tailcat to generate a meshsend://tc... QR code.',
            textAlign: TextAlign.center,
          ),
        ),
      );
    }
    return Padding(
      padding: const EdgeInsets.all(20),
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(16),
            ),
            child: QrImageView(
              data: widget.tailcatUri,
              size: 210,
              backgroundColor: Colors.white,
            ),
          ),
          const SizedBox(height: 14),
          SelectableText(
            widget.tailcatUri,
            maxLines: 2,
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.bodySmall,
          ),
          const SizedBox(height: 10),
          FilledButton.tonalIcon(
            onPressed: () {
              Clipboard.setData(ClipboardData(text: widget.tailcatUri));
              ScaffoldMessenger.of(context).showSnackBar(
                const SnackBar(content: Text('Copied Tailcat URI')),
              );
            },
            icon: const Icon(Icons.copy, size: 18),
            label: const Text('Copy URI'),
          ),
        ],
      ),
    );
  }

  Widget _buildScanTab(BuildContext context, bool isMobile) {
    return Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        children: [
          if (isMobile) ...[
            Expanded(
              child: ClipRRect(
                borderRadius: BorderRadius.circular(12),
                child: MobileScanner(
                  onDetect: (capture) {
                    if (_handledScan) return;
                    for (final barcode in capture.barcodes) {
                      final val = barcode.rawValue;
                      if (val != null &&
                          (val.startsWith('meshsend://tc') || val.startsWith('tc'))) {
                        _handledScan = true;
                        _acceptUri(val);
                        return;
                      }
                    }
                  },
                ),
              ),
            ),
            const SizedBox(height: 12),
          ] else
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 20),
              child: Text('Paste a remote peer\'s meshsend://tc... address below:'),
            ),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _manualController,
                  decoration: const InputDecoration(
                    hintText: 'meshsend://tc...',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  onSubmitted: _acceptUri,
                ),
              ),
              const SizedBox(width: 8),
              FilledButton(
                onPressed: () => _acceptUri(_manualController.text),
                child: const Text('Add'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
