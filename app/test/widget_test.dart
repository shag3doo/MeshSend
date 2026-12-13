import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meshsend_app/ffi/meshsend_bridge.dart';
import 'package:meshsend_app/widgets/qr_sheet.dart';

void main() {
  testWidgets('QrPairingSheet renders Tailcat QR URI and parses pasted address',
      (WidgetTester tester) async {
    MeshPeer? paired;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => ElevatedButton(
              onPressed: () async {
                paired = await showModalBottomSheet<MeshPeer>(
                  context: context,
                  isScrollControlled: true,
                  builder: (_) => const QrPairingSheet(
                    tailcatUri: 'meshsend://tcExampleNode123456',
                  ),
                );
              },
              child: const Text('Open QR'),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('Open QR'));
    await tester.pumpAndSettle();

    // My QR tab shows the URI and Copy button
    expect(find.text('meshsend://tcExampleNode123456'), findsOneWidget);
    expect(find.text('Copy URI'), findsOneWidget);

    // Switch to Scan / Paste tab and add a remote tc... peer
    await tester.tap(find.text('Scan / Paste'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField), 'meshsend://tcRemotePeer999');
    await tester.tap(find.text('Add'));
    await tester.pumpAndSettle();

    expect(paired, isNotNull);
    expect(paired!.routeBadge, 'Tailcat P2P');
    expect(paired!.primaryAddr, 'tcRemotePeer999');
  });
}
