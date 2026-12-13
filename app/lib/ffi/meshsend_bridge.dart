import 'dart:async';
import 'dart:convert';
import 'dart:ffi' as ffi;
import 'dart:io';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

import 'meshsend_bindings.g.dart';

class NodeInfo {
  final String addr;
  final String deviceId;
  final String displayName;
  final String outputDir;
  final String pin;
  final String certFp;
  final String tailcatUri;

  const NodeInfo({
    required this.addr,
    required this.deviceId,
    required this.displayName,
    required this.outputDir,
    required this.pin,
    required this.certFp,
    required this.tailcatUri,
  });

  factory NodeInfo.fromJson(Map<String, dynamic> j) => NodeInfo(
        addr: (j['addr'] ?? '') as String,
        deviceId: (j['device_id'] ?? '') as String,
        displayName: (j['display_name'] ?? '') as String,
        outputDir: (j['output_dir'] ?? '') as String,
        pin: (j['pin'] ?? '') as String,
        certFp: (j['cert_fp'] ?? '') as String,
        tailcatUri: (j['tailcat_uri'] ?? '') as String,
      );

  NodeInfo copyWith({String? outputDir, String? pin}) => NodeInfo(
        addr: addr,
        deviceId: deviceId,
        displayName: displayName,
        outputDir: outputDir ?? this.outputDir,
        pin: pin ?? this.pin,
        certFp: certFp,
        tailcatUri: tailcatUri,
      );
}

class FileReceiveEvent {
  final String sessionId;
  final String sender;
  final String status; // "receiving" or "completed"
  final List<String> fileNames;
  final List<String> savedPaths;
  final int chunksDone;
  final int totalChunks;
  final int totalBytes;

  const FileReceiveEvent({
    required this.sessionId,
    required this.sender,
    required this.status,
    required this.fileNames,
    required this.savedPaths,
    required this.chunksDone,
    required this.totalChunks,
    required this.totalBytes,
  });

  double get fraction =>
      totalChunks > 0 ? (chunksDone / totalChunks).clamp(0.0, 1.0) : 0.0;

  factory FileReceiveEvent.fromJson(Map<String, dynamic> j) => FileReceiveEvent(
        sessionId: (j['session_id'] ?? '') as String,
        sender: (j['sender'] ?? 'Unknown') as String,
        status: (j['status'] ?? 'receiving') as String,
        fileNames: ((j['file_names'] ?? const []) as List).cast<String>(),
        savedPaths: ((j['saved_paths'] ?? const []) as List).cast<String>(),
        chunksDone: (j['chunks_done'] ?? 0) as int,
        totalChunks: (j['total_chunks'] ?? 0) as int,
        totalBytes: (j['total_bytes'] ?? 0) as int,
      );
}

class ReceivedTextMessage {
  final String id;
  final String sender;
  final String text;
  final String receivedAt;

  const ReceivedTextMessage({
    required this.id,
    required this.sender,
    required this.text,
    required this.receivedAt,
  });

  factory ReceivedTextMessage.fromJson(Map<String, dynamic> j) =>
      ReceivedTextMessage(
        id: (j['id'] ?? '') as String,
        sender: (j['sender'] ?? 'Unknown') as String,
        text: (j['text'] ?? '') as String,
        receivedAt: (j['received_at'] ?? '') as String,
      );
}

class PeerEndpoint {
  final String kind;
  final String addr;
  final bool wired;

  const PeerEndpoint({
    required this.kind,
    required this.addr,
    this.wired = false,
  });

  factory PeerEndpoint.fromJson(Map<String, dynamic> j) => PeerEndpoint(
        kind: (j['kind'] ?? 'LAN') as String,
        addr: (j['addr'] ?? '') as String,
        wired: (j['wired'] ?? false) as bool,
      );

  Map<String, dynamic> toJson() => {
        'kind': kind,
        'addr': addr,
        if (wired) 'wired': true,
      };
}

class MeshPeer {
  final String deviceId;
  final String displayName;
  final bool wired;
  final String tailcatAddr;
  final List<PeerEndpoint> endpoints;

  const MeshPeer({
    required this.deviceId,
    required this.displayName,
    this.wired = false,
    this.tailcatAddr = '',
    required this.endpoints,
  });

  String get routeBadge => endpoints.isNotEmpty ? endpoints.first.kind : 'Unknown';
  String get primaryAddr => endpoints.isNotEmpty ? endpoints.first.addr : '';

  factory MeshPeer.fromJson(Map<String, dynamic> j) => MeshPeer(
        deviceId: (j['device_id'] ?? '') as String,
        displayName: (j['display_name'] ?? '') as String,
        wired: (j['wired'] ?? false) as bool,
        tailcatAddr: (j['tailcat_addr'] ?? '') as String,
        endpoints: ((j['endpoints'] ?? const []) as List)
            .map((e) => PeerEndpoint.fromJson(e as Map<String, dynamic>))
            .toList(),
      );

  factory MeshPeer.fromTailcatUri(String raw) {
    final cleaned = raw.trim().replaceFirst('meshsend://', '');
    final shortLabel = cleaned.length > 14 ? '${cleaned.substring(0, 14)}…' : cleaned;
    return MeshPeer(
      deviceId: cleaned,
      displayName: 'Tailcat ($shortLabel)',
      tailcatAddr: cleaned,
      endpoints: [PeerEndpoint(kind: 'Tailcat P2P', addr: cleaned)],
    );
  }

  factory MeshPeer.fromManualAddress(String raw, {int defaultPort = 53417}) {
    final trimmed = raw.trim();
    if (trimmed.startsWith('meshsend://tc') || trimmed.startsWith('tc')) {
      return MeshPeer.fromTailcatUri(trimmed);
    }
    final addr = trimmed.contains(':') ? trimmed : '$trimmed:$defaultPort';
    final isTailnet = trimmed.startsWith('100.');
    return MeshPeer(
      deviceId: addr,
      displayName: trimmed,
      endpoints: [
        PeerEndpoint(kind: isTailnet ? 'Tailnet' : 'LAN', addr: addr),
      ],
    );
  }

  Map<String, dynamic> toJson() => {
        'device_id': deviceId,
        'display_name': displayName,
        if (wired) 'wired': true,
        if (tailcatAddr.isNotEmpty) 'tailcat_addr': tailcatAddr,
        'endpoints': endpoints.map((e) => e.toJson()).toList(),
      };
}

class TransferProgress {
  final String sessionId;
  final String mode;
  final String target;
  final int bytesSent;
  final int totalBytes;
  final int chunksDone;
  final int totalChunks;

  const TransferProgress({
    required this.sessionId,
    required this.mode,
    required this.target,
    required this.bytesSent,
    required this.totalBytes,
    required this.chunksDone,
    required this.totalChunks,
  });

  double get fraction => totalBytes > 0 ? (bytesSent / totalBytes).clamp(0.0, 1.0) : 0.0;

  factory TransferProgress.fromJson(Map<String, dynamic> j) => TransferProgress(
        sessionId: (j['session_id'] ?? '') as String,
        mode: (j['mode'] ?? 'direct') as String,
        target: (j['target'] ?? '') as String,
        bytesSent: (j['bytes_sent'] ?? 0) as int,
        totalBytes: (j['total_bytes'] ?? 0) as int,
        chunksDone: (j['chunks_done'] ?? 0) as int,
        totalChunks: (j['total_chunks'] ?? 0) as int,
      );
}

/// Loads libmeshsend across macOS, iOS, Linux, Android, and Windows.
ffi.DynamicLibrary openMeshSendLibrary() {
  if (Platform.isIOS) return ffi.DynamicLibrary.process();
  if (Platform.isMacOS) {
    final exeDir = File(Platform.resolvedExecutable).parent;
    final bundled = '${exeDir.parent.path}/Frameworks/libmeshsend.dylib';
    for (final path in [bundled, 'libmeshsend.dylib', '../bin/libmeshsend.dylib']) {
      if (File(path).existsSync()) return ffi.DynamicLibrary.open(path);
    }
    return ffi.DynamicLibrary.open('libmeshsend.dylib');
  }
  if (Platform.isWindows) return ffi.DynamicLibrary.open('libmeshsend.dll');
  if (Platform.isLinux) {
    final exeDir = File(Platform.resolvedExecutable).parent;
    final bundled = '${exeDir.path}/lib/libmeshsend.so';
    if (File(bundled).existsSync()) return ffi.DynamicLibrary.open(bundled);
  }
  return ffi.DynamicLibrary.open('libmeshsend.so');
}

/// Isolate-safe Dart FFI bridge to the Go libmeshsend core.
class MeshSendBridge {
  final MeshSendBindings _bindings;
  final StreamController<TransferProgress> _progressController =
      StreamController<TransferProgress>.broadcast();

  MeshSendBridge({ffi.DynamicLibrary? library})
      : _bindings = MeshSendBindings(library ?? openMeshSendLibrary());

  Stream<TransferProgress> get progressStream => _progressController.stream;

  NodeInfo start({String configPath = '', bool enableTailcat = true}) {
    final cfgPtr = configPath.toNativeUtf8().cast<ffi.Char>();
    try {
      final resPtr = _bindings.meshsend_start(cfgPtr, enableTailcat ? 1 : 0);
      final map = _decodeAndFree(resPtr);
      if (map['ok'] != true) {
        throw StateError((map['error'] ?? 'failed to start meshsend') as String);
      }
      return NodeInfo.fromJson(map);
    } finally {
      calloc.free(cfgPtr);
    }
  }

  void stop() => _bindings.meshsend_stop();

  List<MeshPeer> listPeers() {
    final resPtr = _bindings.meshsend_list_peers();
    final raw = resPtr.cast<Utf8>().toDartString();
    _bindings.meshsend_free_string(resPtr);
    final decoded = jsonDecode(raw) as List<dynamic>;
    return decoded
        .map((e) => MeshPeer.fromJson(e as Map<String, dynamic>))
        .toList();
  }

  String setOutputDir(String dir) {
    final dirPtr = dir.toNativeUtf8().cast<ffi.Char>();
    try {
      final resPtr = _bindings.meshsend_set_output_dir(dirPtr);
      final map = _decodeAndFree(resPtr);
      if (map['ok'] != true) {
        throw StateError((map['error'] ?? 'failed to set download path') as String);
      }
      return (map['output_dir'] ?? dir) as String;
    } finally {
      calloc.free(dirPtr);
    }
  }

  String setPin(String pin) {
    final pinPtr = pin.toNativeUtf8().cast<ffi.Char>();
    try {
      final resPtr = _bindings.meshsend_set_pin(pinPtr);
      final map = _decodeAndFree(resPtr);
      if (map['ok'] != true) {
        throw StateError((map['error'] ?? 'failed to set PIN') as String);
      }
      return (map['pin'] ?? '') as String;
    } finally {
      calloc.free(pinPtr);
    }
  }

  List<ReceivedTextMessage> pollReceivedText() {
    final resPtr = _bindings.meshsend_poll_received_text();
    final raw = resPtr.cast<Utf8>().toDartString();
    _bindings.meshsend_free_string(resPtr);
    final decoded = jsonDecode(raw) as List<dynamic>;
    return decoded
        .map((e) => ReceivedTextMessage.fromJson(e as Map<String, dynamic>))
        .toList();
  }

  List<FileReceiveEvent> pollFileEvents() {
    final resPtr = _bindings.meshsend_poll_file_events();
    final raw = resPtr.cast<Utf8>().toDartString();
    _bindings.meshsend_free_string(resPtr);
    final decoded = jsonDecode(raw) as List<dynamic>;
    return decoded
        .map((e) => FileReceiveEvent.fromJson(e as Map<String, dynamic>))
        .toList();
  }

  void cancelSend() => _bindings.meshsend_cancel_send();

  /// Sends files on a background Dart isolate while streaming live progress
  /// back to the UI isolate through a NativeCallable.listener (NativePort-backed).
  /// Pass the same [sessionId] to resume a paused or interrupted transfer.
  Future<void> sendFiles(
    List<String> filePaths,
    List<MeshPeer> targets, {
    String pin = '',
    String sessionId = '',
  }) async {
    final filesJson = jsonEncode(filePaths);
    final targetsJson = jsonEncode(targets.map((p) => p.toJson()).toList());

    final nativeCb =
        ffi.NativeCallable<ffi.Void Function(ffi.Pointer<ffi.Char>)>.listener(
      (ffi.Pointer<ffi.Char> ptr) {
        if (ptr == ffi.nullptr) return;
        try {
          final raw = ptr.cast<Utf8>().toDartString();
          final map = jsonDecode(raw) as Map<String, dynamic>;
          _progressController.add(TransferProgress.fromJson(map));
        } finally {
          _bindings.meshsend_free_string(ptr);
        }
      },
    );

    final cbAddr = nativeCb.nativeFunction.address;
    try {
      final err = await _runSendFilesIsolate(
          sessionId, filesJson, targetsJson, pin, cbAddr);
      if (err != null) throw StateError(err);
    } finally {
      nativeCb.close();
    }
  }

  Future<void> sendText(
    String text,
    List<MeshPeer> targets, {
    String pin = '',
  }) async {
    final targetsJson = jsonEncode(targets.map((p) => p.toJson()).toList());
    final err = await _runSendTextIsolate(text, targetsJson, pin);
    if (err != null) throw StateError(err);
  }

  Map<String, dynamic> _decodeAndFree(ffi.Pointer<ffi.Char> ptr) {
    final raw = ptr.cast<Utf8>().toDartString();
    _bindings.meshsend_free_string(ptr);
    return jsonDecode(raw) as Map<String, dynamic>;
  }

  void dispose() {
    stop();
    _progressController.close();
  }
}

Future<String?> _runSendFilesIsolate(
  String sessionId,
  String filesJson,
  String targetsJson,
  String pin,
  int cbAddr,
) =>
    Isolate.run(() {
      final bindings = MeshSendBindings(openMeshSendLibrary());
      final sPtr = sessionId.toNativeUtf8().cast<ffi.Char>();
      final fPtr = filesJson.toNativeUtf8().cast<ffi.Char>();
      final tPtr = targetsJson.toNativeUtf8().cast<ffi.Char>();
      final pPtr = pin.toNativeUtf8().cast<ffi.Char>();
      try {
        final cb = ffi.Pointer<
            ffi.NativeFunction<
                ffi.Void Function(ffi.Pointer<ffi.Char>)>>.fromAddress(cbAddr);
        final resPtr = bindings.meshsend_send(sPtr, fPtr, tPtr, pPtr, cb);
        final raw = resPtr.cast<Utf8>().toDartString();
        bindings.meshsend_free_string(resPtr);
        final map = jsonDecode(raw) as Map<String, dynamic>;
        return map['ok'] == true ? null : (map['error'] ?? 'send failed') as String;
      } finally {
        calloc.free(sPtr);
        calloc.free(fPtr);
        calloc.free(tPtr);
        calloc.free(pPtr);
      }
    });

Future<String?> _runSendTextIsolate(
  String text,
  String targetsJson,
  String pin,
) =>
    Isolate.run(() {
      final bindings = MeshSendBindings(openMeshSendLibrary());
      final textPtr = text.toNativeUtf8().cast<ffi.Char>();
      final tPtr = targetsJson.toNativeUtf8().cast<ffi.Char>();
      final pPtr = pin.toNativeUtf8().cast<ffi.Char>();
      try {
        final resPtr = bindings.meshsend_send_text(textPtr, tPtr, pPtr);
        final raw = resPtr.cast<Utf8>().toDartString();
        bindings.meshsend_free_string(resPtr);
        final map = jsonDecode(raw) as Map<String, dynamic>;
        return map['ok'] == true ? null : (map['error'] ?? 'send text failed') as String;
      } finally {
        calloc.free(textPtr);
        calloc.free(tPtr);
        calloc.free(pPtr);
      }
    });
