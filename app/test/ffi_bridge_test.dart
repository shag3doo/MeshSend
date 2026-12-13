import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:meshsend_app/ffi/meshsend_bridge.dart';

void main() {
  test('Dart FFI bridge starts libmeshsend, sends text, and streams file progress', () async {
    // Pick an unused local TCP port so this test never collides with a running meshsend serve.
    final probe = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    final port = probe.port;
    await probe.close();

    final tmpDir = await Directory.systemTemp.createTemp('meshsend_ffi_test_');
    final cfgPath = '${tmpDir.path}/config.json';
    await File(cfgPath).writeAsString(
      '{"device_id":"ffi-test-node","display_name":"FFI-Node","listen_port":$port,"output_dir":"${tmpDir.path}/out","pin":"1357","auto_accept":true}',
    );
    final srcFile = File('${tmpDir.path}/hello.txt');
    await srcFile.writeAsString('MeshSend Dart FFI end-to-end payload');

    final bridge = MeshSendBridge();
    final progressEvents = <TransferProgress>[];
    final sub = bridge.progressStream.listen(progressEvents.add);
    try {
      final info = bridge.start(configPath: cfgPath, enableTailcat: false);
      expect(info.deviceId, 'ffi-test-node');
      expect(info.pin, '1357');
      expect(info.certFp, isNotEmpty);

      final peers = bridge.listPeers();
      expect(peers, isA<List<MeshPeer>>());

      final selfPeer = MeshPeer(
        deviceId: info.deviceId,
        displayName: info.displayName,
        endpoints: [PeerEndpoint(kind: 'LAN', addr: '127.0.0.1:$port')],
      );

      // 1. Send text over Isolate.run + FFI with persisted startup PIN and verify receiver inbox receives it
      await bridge.sendText('hello over dart ffi', [selfPeer], pin: '1357');
      final receivedTexts = bridge.pollReceivedText();
      expect(receivedTexts, hasLength(1));
      expect(receivedTexts.first.text, 'hello over dart ffi');
      expect(receivedTexts.first.sender, 'FFI-Node');

      // 2. Update download path & PIN dynamically via FFI
      final customOut = '${tmpDir.path}/custom_downloads';
      expect(bridge.setOutputDir(customOut), customOut);
      expect(bridge.setPin('9876'), '9876');

      // Wrong PIN must be rejected
      await expectLater(
        bridge.sendFiles([srcFile.path], [selfPeer], pin: '0000'),
        throwsA(isA<StateError>()),
      );

      // 3. Send file with valid PIN over Isolate.run + NativeCallable.listener progress stream
      await bridge.sendFiles([srcFile.path], [selfPeer], pin: '9876');
      // Allow NativePort listener event to drain on the isolate event loop
      await Future<void>.delayed(const Duration(milliseconds: 50));

      final received = File('$customOut/hello.txt');
      expect(await received.exists(), isTrue);
      expect(await received.readAsString(), 'MeshSend Dart FFI end-to-end payload');
      expect(progressEvents, isNotEmpty);
      expect(progressEvents.last.fraction, 1.0);

      // 4. Verify receiver file-receive events reported completion with saved path
      final fileEvents = bridge.pollFileEvents();
      expect(fileEvents.any((e) => e.status == 'completed' && e.savedPaths.contains(received.path)), isTrue);
    } finally {
      await sub.cancel();
      bridge.dispose();
      await tmpDir.delete(recursive: true);
    }
  });
}
