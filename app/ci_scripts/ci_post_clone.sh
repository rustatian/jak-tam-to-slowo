#!/bin/sh
set -eu

# Xcode Cloud cannot show the trust question for a package build plugin. This setting lets the OpenAPI generator plugin run.
# "Validatation" is the spelling that Xcode reads.
# https://swiftpackageindex.com/apple/swift-openapi-generator/documentation/swift-openapi-generator/frequently-asked-questions#How-do-I-enable-the-build-plugin-in-Xcode-and-Xcode-Cloud
defaults write com.apple.dt.Xcode IDESkipPackagePluginFingerprintValidatation -bool YES

# Tag builds use CI_TAG; non-tag builds fall back to the latest reachable SemVer tag.
# https://developer.apple.com/documentation/xcode/environment-variable-reference#Variable-for-tag-changes
tag="${CI_TAG:-}"
if [ -z "$tag" ]; then
	tag=$(git -C "$CI_PRIMARY_REPOSITORY_PATH" describe --tags --abbrev=0)
fi

version="${tag#v}"
if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
	printf 'Invalid SemVer tag: %s\n' "$tag" >&2
	exit 1
fi

sed -i '' "s/MARKETING_VERSION = .*;/MARKETING_VERSION = ${version};/" "$CI_PRIMARY_REPOSITORY_PATH/app/Slowo.xcodeproj/project.pbxproj"
