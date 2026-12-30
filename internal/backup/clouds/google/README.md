# google

Google Drive as a [clouds.Provider](../README.md), with the right `drive.file`: Popcan sees what it made with the same client and nothing else.

- **Sign-in** by a code typed at Google's page. The account is `permissionId` of Drive, its name the address.
- **Folders** are found by name below `Popcan` in My Drive and known by their ids. Google allows several of one name, so a path may have several ids: all are read, the oldest is written to.
- **Uploads** carry an id asked for before. The same one sent twice answers 409, so a lost answer makes no twin. 4 MiB go in one request, more in pieces of 10 MiB.
- **Lists** of `data` name 40 of its folders in one question.
- **Deleting** is for good, because the trash counts as used room.
- **`End` does nothing.** Google's revocation takes the right from every client of the project, so it would sign out the owner's other servers too. The owner ends it at the page of the account.
- A 403 is a full account, a limit of speed, one of the day or a no, by its reason.
