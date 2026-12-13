import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';

const _latestReleaseApi =
    'https://api.github.com/repos/shag3doo/MeshSend/releases/latest';

class UpdateInfo {
  final String version;
  final String assetName;
  final String downloadUrl;
  final String? checksumsUrl;
  final String notes;
  final String htmlUrl;

  const UpdateInfo({
    required this.version,
    required this.assetName,
    required this.downloadUrl,
    required this.checksumsUrl,
    required this.notes,
    required this.htmlUrl,
  });
}

/// Compares semantic versions like "0.1.11" vs "0.1.10".
/// Returns true if [candidate] is strictly newer than [current].
bool isNewerVersion(String candidate, String current) {
  List<int> parse(String v) => v
      .trim()
      .replaceFirst(RegExp(r'^v'), '')
      .split('.')
      .map((p) => int.tryParse(p.split('-').first) ?? 0)
      .toList();

  final a = parse(candidate);
  final b = parse(current);
  final len = a.length > b.length ? a.length : b.length;
  for (var i = 0; i < len; i++) {
    final ai = i < a.length ? a[i] : 0;
    final bi = i < b.length ? b[i] : 0;
    if (ai != bi) return ai > bi;
  }
  return false;
}

/// Parses a standard `sha256sum` / `shasum -a 256` text file into `{filename: hash}`.
Map<String, String> parseSha256Sums(String text) {
  final out = <String, String>{};
  for (final rawLine in const LineSplitter().convert(text)) {
    final line = rawLine.trim();
    if (line.isEmpty) continue;
    final m = RegExp(r'^([a-fA-F0-9]{64})\s+\*?(.+)$').firstMatch(line);
    if (m != null) {
      out[m.group(2)!.trim()] = m.group(1)!.toLowerCase();
    }
  }
  return out;
}

/// Checks GitHub Releases for a newer version matching the current OS.
/// Returns null if up-to-date or if no matching asset is published yet.
Future<UpdateInfo?> checkForUpdate(String currentVersion) async {
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 6);
  try {
    final req = await client.getUrl(Uri.parse(_latestReleaseApi));
    req.headers.set(HttpHeaders.userAgentHeader, 'MeshSend/$currentVersion');
    req.headers.set(HttpHeaders.acceptHeader, 'application/vnd.github+json');
    final resp = await req.close();
    if (resp.statusCode != 200) return null;

    final body = await resp.transform(utf8.decoder).join();
    final json = jsonDecode(body) as Map<String, dynamic>;
    final tag = (json['tag_name'] ?? '') as String;
    if (tag.isEmpty || !isNewerVersion(tag, currentVersion)) return null;

    final assets = (json['assets'] as List? ?? const [])
        .cast<Map<String, dynamic>>();

    String? assetName;
    String? downloadUrl;
    String? checksumsUrl;

    for (final a in assets) {
      final name = (a['name'] ?? '') as String;
      final url = (a['browser_download_url'] ?? '') as String;
      if (Platform.isWindows) {
        if (name.startsWith('MeshSend-Setup-') && name.endsWith('.exe')) {
          assetName = name;
          downloadUrl = url;
        } else if (name == 'SHA256SUMS-windows.txt') {
          checksumsUrl = url;
        }
      } else if (Platform.isMacOS) {
        if (name.startsWith('MeshSend-') && name.endsWith('.dmg')) {
          assetName = name;
          downloadUrl = url;
        } else if (name == 'SHA256SUMS-macos.txt') {
          checksumsUrl = url;
        }
      } else if (Platform.isLinux) {
        if (name.startsWith('MeshSend-') && name.endsWith('.AppImage')) {
          assetName = name;
          downloadUrl = url;
        } else if (name == 'SHA256SUMS-linux.txt') {
          checksumsUrl = url;
        }
      }
    }

    if (assetName == null || downloadUrl == null) return null;
    return UpdateInfo(
      version: tag.replaceFirst(RegExp(r'^v'), ''),
      assetName: assetName,
      downloadUrl: downloadUrl,
      checksumsUrl: checksumsUrl,
      notes: (json['body'] ?? '') as String,
      htmlUrl: (json['html_url'] ?? '') as String,
    );
  } finally {
    client.close(force: true);
  }
}

/// Downloads the release asset, verifies SHA-256 against SHA256SUMS-*.txt (when present),
/// and launches the OS-appropriate installer/update step.
Future<String> downloadAndApplyUpdate(
  UpdateInfo info, {
  void Function(double fraction)? onProgress,
}) async {
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 15);
  try {
    // 1. Fetch expected SHA-256 if published
    String? expectedSha256;
    if (info.checksumsUrl != null) {
      final sumReq = await client.getUrl(Uri.parse(info.checksumsUrl!));
      sumReq.headers.set(HttpHeaders.userAgentHeader, 'MeshSend-Updater');
      final sumResp = await sumReq.close();
      if (sumResp.statusCode == 200) {
        final txt = await sumResp.transform(utf8.decoder).join();
        expectedSha256 = parseSha256Sums(txt)[info.assetName];
      }
    }

    // 2. Download installer to temp directory
    final tmpDir = await Directory.systemTemp.createTemp('meshsend_update_');
    final dstFile = File('${tmpDir.path}${Platform.pathSeparator}${info.assetName}');
    final req = await client.getUrl(Uri.parse(info.downloadUrl));
    req.headers.set(HttpHeaders.userAgentHeader, 'MeshSend-Updater');
    final resp = await req.close();
    if (resp.statusCode != 200) {
      throw StateError('Download failed (HTTP ${resp.statusCode})');
    }

    final total = resp.contentLength;
    var received = 0;
    final sink = dstFile.openWrite();
    await for (final chunk in resp) {
      sink.add(chunk);
      received += chunk.length;
      if (total > 0 && onProgress != null) {
        onProgress((received / total).clamp(0.0, 1.0));
      }
    }
    await sink.close();

    // 3. Verify SHA-256 integrity before executing anything
    if (expectedSha256 != null) {
      final digest = await sha256.bind(dstFile.openRead()).first;
      if (digest.toString().toLowerCase() != expectedSha256) {
        await dstFile.delete();
        throw StateError('SHA-256 checksum mismatch for ${info.assetName}');
      }
    }

    // 4. Apply update per OS
    if (Platform.isWindows) {
      await Process.start(
        dstFile.path,
        ['/SILENT', '/CLOSEAPPLICATIONS', '/RESTARTAPPLICATIONS'],
        mode: ProcessStartMode.detached,
      );
      exit(0);
    }
    if (Platform.isMacOS) {
      await Process.run('open', [dstFile.path]);
      return 'Opened ${info.assetName} — drag MeshSend into Applications to finish updating.';
    }
    if (Platform.isLinux) {
      await Process.run('chmod', ['+x', dstFile.path]);
      final currentAppImage = Platform.environment['APPIMAGE'];
      if (currentAppImage != null && currentAppImage.isNotEmpty) {
        await dstFile.copy('$currentAppImage.new');
        await Process.run('chmod', ['+x', '$currentAppImage.new']);
        await File('$currentAppImage.new').rename(currentAppImage);
        await Process.start(currentAppImage, const [], mode: ProcessStartMode.detached);
        exit(0);
      }
      return 'Downloaded ${dstFile.path} (run it to launch v${info.version}).';
    }
    return 'Downloaded ${dstFile.path}';
  } finally {
    client.close(force: true);
  }
}
