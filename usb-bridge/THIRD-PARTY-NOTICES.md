# Third-party packages

Original installers are bundled without modification. Our programs invoke their command-line tools as separate processes, not by copying or linking their implementation.

- usbipd-win 5.3.0, by Frans van Dorsselaer and contributors. GPL-3.0-only; bundled installer includes its own third-party driver notices. Project and corresponding version source: https://github.com/dorssel/usbipd-win/tree/v5.3.0 ; license information: https://github.com/dorssel/usbipd-win/blob/v5.3.0/COPYING.md ; https://github.com/dorssel/usbipd-win/tree/v5.3.0/LICENSES .
- usbip-win2 0.9.8.1, by Vadym Hrynchyshyn and contributors. BSD-2-Clause. Source and copyright notices: https://github.com/vadimgrn/usbip-win2/tree/v.0.9.8.1 ; https://github.com/vadimgrn/usbip-win2/blob/v.0.9.8.1/LICENSE.txt .
- Microsoft .NET 10 runtime and Windows Desktop/ASP.NET runtime components are distributed with Microsoft's runtime license and third-party notices in the published output. https://github.com/dotnet/runtime/blob/main/LICENSE.TXT .

Dependency package integrity values and official download locations are recorded in dependencies.lock.json. Installation also verifies Windows Authenticode trust on the target Windows machine.
