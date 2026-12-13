use framework "AppKit"
use scripting additions

on run
	-- The launch arrives in the environment, never as arguments: the fragment
	-- carries a one-time ticket and a command line is visible in `ps`.
	set decidePage to system attribute "ARGUS_DECIDE_PAGE"
	set launchFragment to system attribute "ARGUS_DECIDE_FRAGMENT"
	set pageURL to current application's NSURL's URLWithString:decidePage
	set browserURL to current application's NSWorkspace's sharedWorkspace()'s URLForApplicationToOpenURL:pageURL
	if browserURL is missing value then return "unsupported"
	set browserID to (current application's NSBundle's bundleWithURL:browserURL)'s bundleIdentifier() as text
	if browserID is not in {"com.apple.Safari", "com.google.Chrome", "company.thebrowser.Browser", "com.brave.Browser", "com.microsoft.edgemac"} then return "unsupported"
	if (current application's NSRunningApplication's runningApplicationsWithBundleIdentifier:browserID)'s |count|() = 0 then return "no-match"
	try
		if browserID is "com.apple.Safari" then return my reuseSafari(decidePage, launchFragment)
		return my reuseChromium(browserID, decidePage, launchFragment)
	on error number -1743
		return "denied"
	end try
end run

on relaunchURL(tabURL, decidePage, launchFragment)
	if tabURL is missing value then return missing value
	considering case
		if tabURL is not decidePage and tabURL does not start with (decidePage & "?") and tabURL does not start with (decidePage & "#") then return missing value
	end considering
	set fragmentStart to offset of "#" in tabURL
	if fragmentStart > 0 then set tabURL to text 1 thru (fragmentStart - 1) of tabURL
	return tabURL & launchFragment
end relaunchURL

on reuseSafari(decidePage, launchFragment)
	tell application id "com.apple.Safari"
		repeat with browserWindow in windows
			repeat with browserTab in tabs of browserWindow
				set destination to my relaunchURL(URL of browserTab, decidePage, launchFragment)
				if destination is not missing value then
					set foundWindow to window id (id of browserWindow)
					set current tab of foundWindow to contents of browserTab
					set miniaturized of foundWindow to false
					set index of foundWindow to 1
					activate
					set URL of current tab of foundWindow to destination
					return "reused"
				end if
			end repeat
		end repeat
	end tell
	return "no-match"
end reuseSafari

on reuseChromium(browserID, decidePage, launchFragment)
	-- Chromium scripting codes keep this independent of a Chrome installation.
	-- CrTb = tab, URL[space] = URL, acTI = active tab index, pmnd = minimized.
	tell application id browserID
		repeat with browserWindow in windows
			set tabURLs to «class URL » of every «class CrTb» of browserWindow
			repeat with n from 1 to count of tabURLs
				set destination to my relaunchURL(item n of tabURLs, decidePage, launchFragment)
				if destination is not missing value then
					set foundWindow to window id (id of browserWindow)
					set «class acTI» of foundWindow to n
					set «class pmnd» of foundWindow to false
					set index of foundWindow to 1
					activate
					set «class URL » of «class CrTb» n of foundWindow to destination
					return "reused"
				end if
			end repeat
		end repeat
	end tell
	return "no-match"
end reuseChromium
