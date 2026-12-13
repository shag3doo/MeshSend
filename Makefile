.PHONY: build test test-all rebuild cabi-mac cabi-linux cabi-win ffigen run-macos package-cli package-dmg package-xcframework package-android package-win clean

build:
	go build -o bin/meshsend ./cmd/meshsend

test:
	go test -v -race ./core ./cabi ./cmd/...

test-all: test cabi-mac
	cd app && flutter analyze --no-fatal-infos --no-fatal-warnings && flutter test

rebuild:
	bash scripts/release.sh local

cabi-mac:
	go build -buildmode=c-shared -o bin/libmeshsend.dylib ./cabi

cabi-linux:
	go build -buildmode=c-shared -o bin/libmeshsend.so ./cabi

cabi-win:
	go build -buildmode=c-shared -o bin/libmeshsend.dll ./cabi

ffigen: cabi-mac
	cd app && dart run ffigen --config ffigen.yaml

run-macos: cabi-mac
	cd app && flutter build macos --debug
	cp bin/libmeshsend.dylib app/build/macos/Build/Products/Debug/MeshSend.app/Contents/Frameworks/
	codesign --force --sign - app/build/macos/Build/Products/Debug/MeshSend.app/Contents/Frameworks/libmeshsend.dylib
	open app/build/macos/Build/Products/Debug/MeshSend.app

package-cli:
	bash scripts/package.sh cli

package-dmg:
	bash scripts/package.sh dmg

package-xcframework:
	bash scripts/package.sh xcframework

package-android:
	bash scripts/package.sh android

package-win:
	bash scripts/package.sh win-dll

clean:
	rm -rf bin dist
